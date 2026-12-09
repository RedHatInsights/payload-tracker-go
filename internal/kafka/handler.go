package kafka

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/confluentinc/confluent-kafka-go/v2/kafka"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"github.com/redhatinsights/payload-tracker-go/internal/config"
	"github.com/redhatinsights/payload-tracker-go/internal/endpoints"
	l "github.com/redhatinsights/payload-tracker-go/internal/logging"
	models "github.com/redhatinsights/payload-tracker-go/internal/models/db"
	"github.com/redhatinsights/payload-tracker-go/internal/models/message"
	"github.com/redhatinsights/payload-tracker-go/internal/queries"
)

type handler struct {
	db                      *gorm.DB
	payloadFieldsRepository queries.PayloadFieldsRepository
}

// OnMessage takes in each payload status message and processes it
func (h *handler) onMessage(ctx context.Context, msg *kafka.Message, cfg *config.TrackerConfig) {
	// Track the time from beginning of handling the message to the insert
	start := time.Now()
	l.Log.Debug("Processing Payload Message ", string(msg.Value))

	payloadStatus := &message.PayloadStatusMessage{}
	sanitizedPayloadStatus := &models.PayloadStatuses{}

	if err := json.Unmarshal(msg.Value, payloadStatus); err != nil {
		// PROBE: Add probe here for error unmarshaling JSON
		if cfg.DebugConfig.LogStatusJson {
			l.Log.Error("ERROR: Unmarshaling Payload Status Event: ", err, " Raw Message: ", string(msg.Value))
		} else {
			l.Log.Error("ERROR: Unmarshaling Payload Status Event: ", err)
		}
		endpoints.IncInvalidConsumerRequestIDs()
		return
	}

	if !validateRequestID(cfg.RequestConfig.ValidateRequestIDLength, payloadStatus.RequestID) {
		endpoints.IncInvalidConsumerRequestIDs()
		return
	}

	// Sanitize the payload
	sanitizePayload(payloadStatus)

	// Upsert into Payloads Table
	payload := createPayload(payloadStatus)

	upsertResult, payloadId := queries.UpsertPayloadByRequestId(h.db, payloadStatus.RequestID, payload)
	if upsertResult.Error != nil {
		l.Log.Error("ERROR Payload table upsert failed: ", upsertResult.Error)
		endpoints.IncMessageProcessErrors()
		return
	}
	sanitizedPayloadStatus.PayloadId = payloadId

	// Check if service/source/status are in table
	// this section checks the subsequent DB tables to see if the service_id, source_id, and status_id exist for the given message
	l.Log.Debug("Adding Status, Sources, and Services to sanitizedPayload")

	// Status & Service: Always defined in the message
	existingStatus := h.payloadFieldsRepository.GetStatus(payloadStatus.Status)
	existingService := h.payloadFieldsRepository.GetService(payloadStatus.Service)

	if (models.Statuses{}) == existingStatus {
		statusResult, newStatus := queries.CreateStatusTableEntry(h.db, payloadStatus.Status)
		if statusResult.Error != nil {
			l.Log.Error("Error Creating Statuses Table Entry ERROR: ", statusResult.Error)
			endpoints.IncMessageProcessErrors()
			return
		}

		sanitizedPayloadStatus.Status = newStatus
	} else {
		sanitizedPayloadStatus.Status = existingStatus
	}

	if (models.Services{}) == existingService {
		serviceResult, newService := queries.CreateServiceTableEntry(h.db, payloadStatus.Service)
		if serviceResult.Error != nil {
			l.Log.Error("Error Creating Service Table Entry ERROR: ", serviceResult.Error)
			endpoints.IncMessageProcessErrors()
			return
		}

		sanitizedPayloadStatus.Service = newService
	} else {
		sanitizedPayloadStatus.Service = existingService
	}

	// Sources
	if payloadStatus.Source != "" {
		existingSource := h.payloadFieldsRepository.GetSource(payloadStatus.Source)

		if (models.Sources{}) == existingSource {
			result, newSource := queries.CreateSourceTableEntry(h.db, payloadStatus.Source)
			if result.Error != nil {
				l.Log.Error("Error Creating Sources Table Entry ERROR: ", result.Error)
				endpoints.IncMessageProcessErrors()
				return
			}

			sanitizedPayloadStatus.Source = newSource
		} else {
			sanitizedPayloadStatus.Source = existingSource
		}
	}

	if payloadStatus.StatusMSG != "" {
		sanitizedPayloadStatus.StatusMsg = payloadStatus.StatusMSG
	}

	// Insert Date
	sanitizedPayloadStatus.Date = payloadStatus.Date.Time

	// Insert payload into DB
	endpoints.ObserveMessageProcessTime(time.Since(start))
	endpoints.IncMessagesProcessed()

	retries, attempts := cfg.DatabaseConfig.DBRetries, 0
	var insertErr error
	for retries > attempts {
		insertErr = queries.InsertPayloadStatus(h.db, sanitizedPayloadStatus).Error

		if insertErr == nil {
			break
		}

		l.Log.WithFields(logrus.Fields{"attempts": attempts}).Debug("Failed to insert sanitized PayloadStatus with ERROR: ", insertErr)
		attempts += 1
	}

	if attempts >= retries && retries > 0 {
		l.Log.WithFields(logrus.Fields{
			"request_id": payloadStatus.RequestID,
			"service":    payloadStatus.Service,
			"status":     payloadStatus.Status,
			"date":       sanitizedPayloadStatus.Date.Format(time.RFC3339Nano),
			"error":      insertErr,
		}).Error("ERROR: All retries exhausted for PayloadStatus insert")
		endpoints.IncMessageProcessErrors()
	}
}

// canonicalUUIDLength is the length of a dashed UUID string, e.g.
// "0e71e590-19e8-456e-8439-6cec9a1ae074". The platform gateway (Envoy)
// generates request IDs in this format.
const canonicalUUIDLength = 36

// validateRequestID accepts request IDs that match the configured length
// (legacy 32-char 3scale IDs by default) or canonical dashed UUIDs generated
// by the gateway. A configured length of 0 disables validation.
func validateRequestID(requestIDLength int, requestID string) bool {
	if requestIDLength == 0 {
		return true
	}

	if len(requestID) == requestIDLength {
		return true
	}

	return isCanonicalUUID(requestID)
}

func isCanonicalUUID(id string) bool {
	if len(id) != canonicalUUIDLength {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

func sanitizePayload(msg *message.PayloadStatusMessage) {
	// Set default fields to lowercase
	msg.Service = strings.ToLower(msg.Service)
	msg.Status = strings.ToLower(msg.Status)
	if msg.Source != "" {
		msg.Source = strings.ToLower((msg.Source))
	}
}

func createPayload(msg *message.PayloadStatusMessage) (table models.Payloads) {
	payloadTable := models.Payloads{
		Id:          msg.PayloadID,
		RequestId:   msg.RequestID,
		Account:     msg.Account,
		OrgId:       msg.OrgID,
		SystemId:    msg.SystemID,
		CreatedAt:   msg.Date.Time,
		InventoryId: msg.InventoryID,
	}

	return payloadTable
}
