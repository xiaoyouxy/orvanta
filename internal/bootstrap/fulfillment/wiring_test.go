package fulfillmentwiring

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dujiao-next/internal/i18n"
	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	fulfillmenttransport "github.com/dujiao-next/internal/modules/fulfillment/transport/http"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

type errManualCreator struct {
	err error
}

func (e errManualCreator) CreateManual(fulfillmenttransport.CreateManualInput) (*fulfillmentdomain.Fulfillment, error) {
	return nil, mapFulfillmentTransportError(e.err)
}

type noopAdminOrderReader struct{}

func (noopAdminOrderReader) GetOrderForAdmin(uint) (*orderdomain.Order, error) { return nil, nil }

func TestAdminCreateFulfillmentMapsProcurementNotFailedToBadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mapped := mapFulfillmentTransportError(fulfillmentapp.ErrProcurementNotFailed)
	if !errors.Is(mapped, fulfillmenttransport.ErrProcurementNotFailed) {
		t.Fatalf("expected mapped error to match fulfillmenttransport.ErrProcurementNotFailed, got %v", mapped)
	}

	handler := fulfillmenttransport.NewAdminHandler(
		errManualCreator{err: fulfillmentapp.ErrProcurementNotFailed},
		noopAdminOrderReader{},
	)
	router := gin.New()
	router.POST("/fulfillments", func(c *gin.Context) {
		c.Set("admin_id", uint(7))
		handler.AdminCreateFulfillment(c)
	})

	req := httptest.NewRequest(http.MethodPost, "/fulfillments", bytes.NewBufferString(`{"order_id":12,"payload":"manual"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Lang", i18n.LocaleEN)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	var body struct {
		StatusCode int    `json:"status_code"`
		Msg        string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v (raw=%s)", err, rec.Body.String())
	}
	if body.StatusCode != response.CodeBadRequest {
		t.Fatalf("status_code want %d got %d (raw=%s)", response.CodeBadRequest, body.StatusCode, rec.Body.String())
	}
	wantMsg := i18n.T(i18n.LocaleEN, "error.fulfillment_procurement_not_failed")
	if body.Msg != wantMsg {
		t.Fatalf("msg want %q got %q", wantMsg, body.Msg)
	}
}
