package endpoints_db_test

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/google/uuid"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"

	"github.com/redhatinsights/payload-tracker-go/internal/endpoints"
	"github.com/redhatinsights/payload-tracker-go/internal/models"
	"github.com/redhatinsights/payload-tracker-go/internal/structs"
	"github.com/redhatinsights/payload-tracker-go/internal/utils/test"
)

var _ = Describe("Statuses with DB", func() {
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

	Context("With more payload statuses than page_size", func() {
		It("returns the total count and a single page of data", func() {
			handler = http.HandlerFunc(endpoints.Statuses)

			suffix := uuid.New().String()
			serviceName := fmt.Sprintf("test-service-%s", suffix)

			sourceData := models.Sources{Name: "test-source-" + suffix}
			serviceData := models.Services{Name: serviceName}
			statusData := models.Statuses{Name: "test-status-" + suffix}
			payloadData := models.Payloads{
				Account:     "test",
				RequestId:   uuid.New().String(),
				InventoryId: uuid.New().String(),
				SystemId:    uuid.New().String(),
			}

			Expect(db().Create(&sourceData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&serviceData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&statusData).Error).ToNot(HaveOccurred())
			Expect(db().Create(&payloadData).Error).ToNot(HaveOccurred())

			// Use today's date so the insert lands in an existing partition.
			payloadDate := time.Now().UTC()
			for i := 0; i < 3; i++ {
				payloadStatusData := models.PayloadStatuses{
					PayloadId: payloadData.Id,
					Status:    statusData,
					Source:    sourceData,
					Service:   serviceData,
					StatusMsg: fmt.Sprintf("test-status-msg-%d", i),
					Date:      payloadDate,
				}
				Expect(db().Create(&payloadStatusData).Error).ToNot(HaveOccurred())
			}

			query["service"] = serviceName
			query["page_size"] = 2

			req, err := test.MakeTestRequest("/api/v1/statuses", query)
			Expect(err).To(BeNil())

			handler.ServeHTTP(rr, req)
			Expect(rr.Code).To(Equal(200))

			respData := structs.StatusesData{}

			readBody, _ := ioutil.ReadAll(rr.Body)
			Expect(json.Unmarshal(readBody, &respData)).To(Succeed())

			Expect(respData.Count).To(Equal(int64(3)))
			Expect(respData.Data).To(HaveLen(2))
		})
	})
})
