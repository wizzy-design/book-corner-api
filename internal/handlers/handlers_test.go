package handlers

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestCreateOrderHandler_Validation(t *testing.T) {
	r := gin.New()
	r.POST("/orders", CreateOrderHandler(nil, nil, nil, "", ""))

	tests := []struct {
		name string
		body string
	}{
		{
			name: "missing required fields",
			body: `{}`,
		},
		{
			name: "paystack without email",
			body: `{"customer_name":"Ada","phone":"08012345678","address":"12 Road","payment_method":"paystack","items":[{"book_id":1,"quantity":1}]}`,
		},
		{
			name: "paystack with empty email",
			body: `{"customer_name":"Ada","phone":"08012345678","email":"","address":"12 Road","payment_method":"paystack","items":[{"book_id":1,"quantity":1}]}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestBookLookupHandler_MissingQuery(t *testing.T) {
	r := gin.New()
	r.GET("/admin/books/lookup", BookLookupHandler(""))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin/books/lookup", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestPaymentWebhookHandler_InvalidSignature(t *testing.T) {
	r := gin.New()
	r.POST("/payments/webhook", PaymentWebhookHandler(nil, "secret", nil))

	req := httptest.NewRequest(http.MethodPost, "/payments/webhook", bytes.NewBufferString(`{"event":"charge.success"}`))
	req.Header.Set("x-paystack-signature", "bad-signature")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}
