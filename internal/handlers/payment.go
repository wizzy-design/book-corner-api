package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/wizzy-design/book-corner-api/internal/email"
	"github.com/wizzy-design/book-corner-api/internal/models"
	"github.com/wizzy-design/book-corner-api/internal/paystack"
	"github.com/wizzy-design/book-corner-api/internal/repository"
)

func PaymentWebhookHandler(pool *pgxpool.Pool, secretKey string, emailSender *email.Sender) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Read raw request body
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code":    "bad_request",
					"message": "failed to read request body",
				},
			})
			return
		}

		// Verify the cryptographic signature
		signature := c.GetHeader("x-paystack-signature")
		if signature == "" || !paystack.VerifyWebhookSignature(body, signature, secretKey) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"code": "unauthorized",
					"message": "invalid webhook signature",
				},
			})
			return
		}

		// Parse the event
		var event paystack.WebhookEvent
		if err := json.Unmarshal(body, &event); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "bad_request",
					"message": "failed to parse event json",
				},
			})
			return
		}

		// Handle "charge.success"
		if event.Event == "charge.success" && event.Data.Status == "success" {
			order, err := repository.GetOrderByReference(pool, event.Data.Reference)
			if err != nil {
				if errors.Is(err, repository.ErrOrderNotFound) {
					log.Printf("Webhook received for unknown reference: %s\n", event.Data.Reference)
				} else {
					log.Printf("Failed to fetch order for webhook: %v\n", err)
					c.JSON(http.StatusInternalServerError, gin.H{
						"error": gin.H{
							"code": "internal_error",
							"message": "failed to fetch order",
						},
					})
					return
				}
			} else if order.PaymentStatus != models.PaymentStatusPaid {
				if err := repository.MarkOrderPaidByReference(pool, event.Data.Reference); err != nil {
					log.Printf("Failed to mark order as paid: %v\n", err)
					c.JSON(http.StatusInternalServerError, gin.H{
						"error": gin.H{
							"code": "internal_error",
							"message": "failed to update order status",
						},
					})
					return
				}

				order.PaymentStatus = models.PaymentStatusPaid
				order.Status = models.OrderStatusConfirmed
				go emailSender.SendOrderConfirmation(order)
				log.Printf("Order with reference %s successfully marked as paid\n", event.Data.Reference)
			}
		}

		// Paystack expects a 200 OK acknowledgement
		c.JSON(http.StatusOK, gin.H{"status": "acknowledged"})
	}
}

func VerifyOrderPaymentHandler(pool *pgxpool.Pool, paystackClient *paystack.Client, emailSender *email.Sender) gin.HandlerFunc {
	return func(c *gin.Context){
		orderID, err := strconv.Atoi(c.Param("id"))
		if err != nil || orderID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "validation_failed",
					"message": "invalid order id",
				},
			})
			return
		}

		order, err := repository.GetOrderByID(pool, orderID)
		if err != nil {
			if errors.Is(err, repository.ErrOrderNotFound){
				c.JSON(http.StatusNotFound, gin.H{
					"error": gin.H{
						"code": "not_found",
						"message": "order not found",
					},
				})
				return
			}

			c.JSON(http.StatusInternalServerError, gin.H{
				"error": gin.H{
					"code": "internal_error",
					"message": "failed to fetch order",
				},
			})
			return
		}

		// Already paid - return immediately without calling Paystack again
		if order.PaymentStatus == models.PaymentStatusPaid {
			c.JSON(http.StatusOK, gin.H{"data": order})
			return
		}

		if order.PaymentMethod != models.PaymentMethodPaystack || order.PaymentReference == nil || *order.PaymentReference == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "validation_failed",
					"message": "order does not have a Paystack payment reference",
				},
			})
			return
		}

		verifyResp, err := paystackClient.VerifyTransaction(c.Request.Context(), *order.PaymentReference)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": gin.H{
					"code": "payment_verification_failed",
					"message": err.Error(),
				},
			})
			return
		}

		if verifyResp.Data.Status == "success" {
			if verifyResp.Data.Amount != order.Total*100 {
				c.JSON(http.StatusBadGateway, gin.H{
					"error": gin.H{
						"code": "payment_amount_mismatch",
						"message": "verified payment amount does not match order total",
					},
				})
				return
			}

			if err := repository.MarkOrderPaidByReference(pool, *order.PaymentReference); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"code": "internal_error",
						"message": "failed to update order payment status",
					},
				})
				return
			}
			order.PaymentStatus = models.PaymentStatusPaid
			order.Status = models.OrderStatusConfirmed

			go emailSender.SendOrderConfirmation(order)
		}

		c.JSON(http.StatusOK, gin.H{
			"data": order,
		})
	}
}