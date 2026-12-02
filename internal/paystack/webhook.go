package paystack

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
)

// Minimal Paystack webhook payload we care about
type WebhookEvent struct {
	Event string `json:"event"`
	Data struct {
		Reference string `json:"reference"`
		Status string `json:"status"`
		Amount int `json:"amount"` // In kobo
	} `json:"data"`
}

// Checks if the x-paystack-signature matches HMAC-SHA512 of the body
func VerifyWebhookSignature(rawBody []byte, signature string, secretKey string) bool {
	h := hmac.New(sha512.New, []byte(secretKey))
	h.Write(rawBody)
	expectedSignature := hex.EncodeToString(h.Sum(nil))

	return hmac.Equal([]byte(expectedSignature), []byte(signature))
}