package endpoints_db_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"github.com/redhatinsights/payload-tracker-go/internal/endpoints"
	"github.com/redhatinsights/payload-tracker-go/internal/models"
	"github.com/redhatinsights/payload-tracker-go/internal/structs"
	"github.com/redhatinsights/payload-tracker-go/internal/utils/test"
)

var _ = Describe("Payloads with DB", func() {
	var (
		handler http.Handler
		rr      *httptest.ResponseRecorder
		query   map[string]interface{}
	)

	db := test.WithDatabase()

	BeforeEach(func() {
		rr = httptest.NewRecorder()

		query = make(map[string]interface{})

		endpoints.Db = db
	})

	Context("With payloads data in DB", func() {
		It("retrieves payload", func() {
			handler = http.HandlerFunc(endpoints.Payloads)

			inventoryId := uuid.New().String()

			query["inventory_id"] = inventoryId
			req, err := test.MakeTestRequest("/api/v1/payloads", query)
			Expect(err).To(BeNil())

			payloadData := models.Payloads{
				Account:     "test",
				RequestId:   uuid.New().String(),
				InventoryId: inventoryId,
				SystemId:    uuid.New().String(),
			}

			Expect(db().Create(&payloadData).Error).ToNot(HaveOccurred())

			handler.ServeHTTP(rr, req)
			Expect(rr.Code).To(Equal(200))
			Expect(rr.Body).ToNot(BeNil())

			payloadRespData := structs.PayloadsData{}

			readBody, _ := ioutil.ReadAll(rr.Body)
			json.Unmarshal(readBody, &payloadRespData)

			Expect(payloadRespData.Data[0].RequestId).To(Equal(payloadData.RequestId))
			Expect(payloadRespData.Data[0].InventoryId).To(Equal(payloadData.InventoryId))
			Expect(payloadRespData.Data[0].SystemId).To(Equal(payloadData.SystemId))
		})
	})

	Context("With more payloads than page_size", func() {
		It("returns the total count and a single page of data", func() {
			handler = http.HandlerFunc(endpoints.Payloads)

			account := fmt.Sprintf("test-account-%s", uuid.New().String())
			query["account"] = account
			query["page_size"] = 2

			for i := 0; i < 3; i++ {
				payloadData := models.Payloads{
					Account:     account,
					RequestId:   uuid.New().String(),
					InventoryId: uuid.New().String(),
					SystemId:    uuid.New().String(),
				}
				Expect(db().Create(&payloadData).Error).ToNot(HaveOccurred())
			}

			req, err := test.MakeTestRequest("/api/v1/payloads", query)
			Expect(err).To(BeNil())

			handler.ServeHTTP(rr, req)
			Expect(rr.Code).To(Equal(200))

			payloadRespData := structs.PayloadsData{}

			readBody, _ := ioutil.ReadAll(rr.Body)
			Expect(json.Unmarshal(readBody, &payloadRespData)).To(Succeed())

			Expect(payloadRespData.Count).To(Equal(int64(3)))
			Expect(payloadRespData.Data).To(HaveLen(2))
		})
	})

	Context("With payload statuses data in DB", func() {
		It("retrieves request_id payload", func() {
			handler = http.HandlerFunc(endpoints.RequestIdPayloads)

			requestId := uuid.New().String()

			payloadData := models.Payloads{
				Account:     "test",
				RequestId:   requestId,
				InventoryId: uuid.New().String(),
				SystemId:    uuid.New().String(),
			}
			statusData := models.Statuses{Name: fmt.Sprintf("test-status-%d", time.Now().Unix())}
			sourceData := models.Sources{Name: fmt.Sprintf("test-source-%d", time.Now().Unix())}
			serviceData := models.Services{Name: fmt.Sprintf("test-service-%d", time.Now().Unix())}

			Expect(db().Create(&statusData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&sourceData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&serviceData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&payloadData).Error).ToNot(HaveOccurred())

			payloadDate := time.Now().UTC()
			payloadStatusData := models.PayloadStatuses{
				PayloadId: payloadData.Id,
				Status:    statusData,
				Source:    sourceData,
				Service:   serviceData,
				StatusMsg: "test-status-msg",
				Date:      payloadDate,
			}
			Expect(db().Create(&payloadStatusData).Error).ToNot(HaveOccurred())

			req, err := test.MakeTestRequest(fmt.Sprintf("/api/v1/payloads/%s", requestId), query)
			Expect(err).To(BeNil())

			rctx := chi.NewRouteContext()
			rctx.URLParams.Add("request_id", requestId)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

			handler.ServeHTTP(rr, req)

			Expect(rr.Code).To(Equal(200))
			Expect(rr.Body).ToNot(BeNil())

			respData := structs.PayloadRetrievebyID{}

			readBody, _ := ioutil.ReadAll(rr.Body)
			json.Unmarshal(readBody, &respData)

			Expect(respData.Data[0].Service).To(Equal(payloadStatusData.Service.Name))
			Expect(respData.Data[0].Account).To(Equal(payloadData.Account))
			Expect(respData.Data[0].OrgID).To(Equal(payloadData.OrgId))
			Expect(respData.Data[0].RequestID).To(Equal(payloadData.RequestId))
			Expect(respData.Data[0].InventoryID).To(Equal(payloadData.InventoryId))
			Expect(respData.Data[0].SystemID).To(Equal(payloadData.SystemId))
			Expect(respData.Data[0].Status).To(Equal(payloadStatusData.Status.Name))
			Expect(respData.Data[0].StatusMsg).To(Equal(payloadStatusData.StatusMsg))
			Expect(respData.Data[0].Source).To(Equal(payloadStatusData.Source.Name))
		})
	})

	Context("With sort_by=status on /payloads/{request_id}", func() {
		for _, verbosity := range []string{"0", "1", "2"} {
			verbosity := verbosity
			It(fmt.Sprintf("orders statuses by name at verbosity %s", verbosity), func() {
				handler = http.HandlerFunc(endpoints.RequestIdPayloads)

				requestId := uuid.New().String()
				suffix := uuid.New().String()

				payloadData := models.Payloads{
					Account:     "test",
					RequestId:   requestId,
					InventoryId: uuid.New().String(),
					SystemId:    uuid.New().String(),
				}
				sourceData := models.Sources{Name: "test-source-" + suffix}
				serviceData := models.Services{Name: "test-service-" + suffix}
				// Created in reverse order, so an ordered result can't come from insertion order.
				statusB := models.Statuses{Name: "b-status-" + suffix}
				statusA := models.Statuses{Name: "a-status-" + suffix}

				Expect(db().Create(&sourceData).Error).ToNot(HaveOccurred())
				Expect(db().Create(&serviceData).Error).ToNot(HaveOccurred())
				Expect(db().Create(&statusB).Error).ToNot(HaveOccurred())
				Expect(db().Create(&statusA).Error).ToNot(HaveOccurred())
				Expect(db().Create(&payloadData).Error).ToNot(HaveOccurred())

				for _, status := range []models.Statuses{statusB, statusA} {
					payloadStatusData := models.PayloadStatuses{
						PayloadId: payloadData.Id,
						Status:    status,
						Source:    sourceData,
						Service:   serviceData,
						StatusMsg: "test-status-msg",
						Date:      time.Now().UTC(),
					}
					Expect(db().Create(&payloadStatusData).Error).ToNot(HaveOccurred())
				}

				query["sort_by"] = "status"
				query["sort_dir"] = "asc"
				query["verbosity"] = verbosity
				req, err := test.MakeTestRequest(fmt.Sprintf("/api/v1/payloads/%s", requestId), query)
				Expect(err).To(BeNil())

				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("request_id", requestId)
				req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

				handler.ServeHTTP(rr, req)

				Expect(rr.Code).To(Equal(200))

				respData := structs.PayloadRetrievebyID{}

				readBody, _ := ioutil.ReadAll(rr.Body)
				Expect(json.Unmarshal(readBody, &respData)).To(Succeed())

				Expect(respData.Data).To(HaveLen(2))
				Expect(respData.Data[0].Status).To(Equal(statusA.Name))
				Expect(respData.Data[1].Status).To(Equal(statusB.Name))
			})
		}
	})
})
