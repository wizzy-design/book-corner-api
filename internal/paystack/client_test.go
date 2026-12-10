package paystack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestInitializeTransaction_CallbackURL(t *testing.T) {
	tests := []struct {
		name            string
		callbackURL     string
		wantCallbackKey bool
	}{
		{
			name:            "includes callback_url when provided",
			callbackURL:     "https://book-cornerr.vercel.app/orders/42",
			wantCallbackKey: true,
		},
		{
			name:            "omits callback_url when empty",
			callbackURL:     "",
			wantCallbackKey: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var captured map[string]any

			client := NewClient("sk_test_123")
			client.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatalf("read request body: %v", err)
				}
				if err := json.Unmarshal(body, &captured); err != nil {
					t.Fatalf("unmarshal request body: %v", err)
				}

				respBody := `{"status":true,"message":"Authorization URL created","data":{"authorization_url":"https://checkout.paystack.com/abc","access_code":"abc","reference":"bc_42_1"}}`
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader(respBody)),
					Header:     make(http.Header),
				}, nil
			})

			_, err := client.InitializeTransaction(context.Background(), "ada@example.com", 5000, "bc_42_1", tc.callbackURL)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			got, exists := captured["callback_url"]
			if exists != tc.wantCallbackKey {
				t.Fatalf("callback_url presence = %v, want %v (payload: %v)", exists, tc.wantCallbackKey, captured)
			}
			if tc.wantCallbackKey && got != tc.callbackURL {
				t.Fatalf("callback_url = %v, want %q", got, tc.callbackURL)
			}
		})
	}
}
