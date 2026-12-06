package email

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"time"

	"github.com/wizzy-design/book-corner-api/internal/models"
)

type Sender struct {
	apiKey string
	from string
	httpClient *http.Client
}

func NewSender(apiKey string) *Sender {
	return &Sender{
		apiKey: apiKey,
		from:   "Book Corner <onboarding@resend.dev>",
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

const orderConfirmationTemplate = `
<!DOCTYPE html>
<html>
<head>
  <meta charset="UTF-8">
  <style>
    body { font-family: Arial, sans-serif; color: #333; line-height: 1.6; }
    .container { max-width: 600px; margin: 0 auto; padding: 20px; border: 1px solid #eee; border-radius: 8px; }
    .header { background-color: #1a1a2e; color: #ffffff; padding: 16px; text-align: center; border-radius: 6px 6px 0 0; }
    .details { margin: 20px 0; }
    .total { font-size: 18px; font-weight: bold; color: #1a1a2e; }
    .footer { font-size: 12px; color: #888; text-align: center; margin-top: 24px; }
  </style>
</head>
<body>
  <div class="container">
    <div class="header">
      <h2>Book Corner — Order Confirmed!</h2>
    </div>
    <div class="details">
      <p>Hi <strong>{{.CustomerName}}</strong>,</p>
      <p>Thank you for your order! Your order <strong>#{{.ID}}</strong> has been confirmed.</p>
      <p><strong>Delivery Address:</strong> {{.Address}}</p>
      <p><strong>Payment Method:</strong> {{.PaymentMethod}}</p>
      <p class="total">Total: ₦{{.Total}}</p>
    </div>
    <div class="footer">
      <p>Thank you for shopping with Book Corner.</p>
    </div>
  </div>
</body>
</html>
`

func (s *Sender) sendEmail(to []string, subject, htmlBody string) error {
	payload := map[string]any{
		"from":    s.from,
		"to":      to,
		"subject": subject,
		"html":    htmlBody,
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("failed to marshal email payload: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, "https://api.resend.com/emails", bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create email request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("resend rejected email: status %d", resp.StatusCode)
	}

	return nil
}

func (s *Sender) SendOrderConfirmation(order models.Order) {
	if order.Email == nil || *order.Email == "" {
		return
	}

	// Skip sending if Resend API key is not configured (e.g. local dev)
	if s.apiKey == "" {
		log.Printf("RESEND_API_KEY not configured; skipping confirmation email for order #%d (%s)\n", order.ID, *order.Email)
		return
	}

	tmpl, err := template.New("orderConfirmation").Parse(orderConfirmationTemplate)
	if err != nil {
		log.Printf("Failed to parse email template: %v\n", err)
		return
	}

	var body bytes.Buffer
	if err := tmpl.Execute(&body, order); err != nil {
		log.Printf("Failed to render email template: %v\n", err)
		return
	}

	subject := fmt.Sprintf("Book Corner - Order #%d Confirmed", order.ID)
	if err := s.sendEmail([]string{*order.Email}, subject, body.String()); err != nil {
		log.Printf("Failed to send confirmation email for order #%d: %v\n", order.ID, err)
		return
	}

	log.Printf("Confirmation email sent for order #%d to %s\n", order.ID, *order.Email)
}

const adminNewOrderTemplate = `
<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"></head>
<body style="font-family: Arial, sans-serif; color: #333; line-height: 1.6;">
  <h2>New Order #{{.ID}}</h2>
  <p><strong>Customer:</strong> {{.CustomerName}} ({{.Phone}})</p>
  <p><strong>Address:</strong> {{.Address}}</p>
  <p><strong>Payment Method:</strong> {{.PaymentMethod}} ({{.PaymentStatus}})</p>
  <p><strong>Total:</strong> ₦{{.Total}}</p>
</body>
</html>
`

func (s *Sender) SendAdminNewOrderNotification(adminEmail string, order models.Order) {
	if adminEmail == "" {
		return
	}

	if s.apiKey == "" {
		log.Printf("RESEND_API_KEY not configured; skipping admin notification for order #%d\n", order.ID)
		return
	}

	tmpl, err := template.New("adminNewOrder").Parse(adminNewOrderTemplate)
	if err != nil {
		log.Printf("Failed to parse admin email template: %v\n", err)
		return
	}

	var body bytes.Buffer
	if err := tmpl.Execute(&body, order); err != nil {
		log.Printf("Failed to render admin email template: %v\n", err)
		return
	}

	subject := fmt.Sprintf("Book Corner - New Order #%d (₦%d)", order.ID, order.Total)
	if err := s.sendEmail([]string{adminEmail}, subject, body.String()); err != nil {
		log.Printf("Failed to send admin notification for order #%d: %v\n", order.ID, err)
		return
	}

	log.Printf("Admin notification sent for order #%d to %s\n", order.ID, adminEmail)
}