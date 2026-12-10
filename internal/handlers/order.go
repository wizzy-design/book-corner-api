package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/wizzy-design/book-corner-api/internal/email"
	"github.com/wizzy-design/book-corner-api/internal/models"
	"github.com/wizzy-design/book-corner-api/internal/paystack"
	"github.com/wizzy-design/book-corner-api/internal/repository"
)

func CreateOrderHandler(pool *pgxpool.Pool, paystackClient *paystack.Client, emailSender *email.Sender, adminEmail string, frontendURL string) gin.HandlerFunc {
	return func(c *gin.Context){
		var req models.CreateOrderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "validation_failed",
					"message": "Failed to bind into JSON",
				},
			})
			return
		}

		if req.PaymentMethod == models.PaymentMethodPaystack &&
			(req.Email == nil || *req.Email == "") {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "validation_failed",
					"message": "Email is required for Paystack payments",
				},
			})
			return
		}

		// Run database transaction (deduct stock, insert order)
		order, err := repository.CreateOrder(pool, req); 
		if err != nil {
			if errors.Is(err, repository.ErrBookNotFound){
				c.JSON(http.StatusNotFound, gin.H{
					"error": gin.H{
						"code": "not_found",
						"message": err.Error(),
					},
				})
				return
			}

			if errors.Is(err, repository.ErrBookNotPublished){
				c.JSON(http.StatusBadRequest, gin.H{
					"error": gin.H{
						"code": "book_unavailable",
						"message": err.Error(),
					},
				})
				return
			}

			if errors.Is(err, repository.ErrInsufficientStock) {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": gin.H{
						"code": "insufficient_stock",
						"message": err.Error(),
					},
				})
				return
			}

			c.JSON(http.StatusInternalServerError, gin.H{
				"error": gin.H{
					"code":    "internal_error",
					"message": "Failed to create order",
				},
			})
			return
		}

		// Notify admin asynchronously about the new order
		if emailSender != nil {
			go emailSender.SendAdminNewOrderNotification(adminEmail, order)
		}

		// If payment is Paystack, initialize checkout session
		if req.PaymentMethod == models.PaymentMethodPaystack {
			ref := fmt.Sprintf("bc_%d_%d", order.ID, time.Now().Unix())
			var callbackURL string
			if frontendURL != "" {
				callbackURL = fmt.Sprintf("%s/orders/%d", strings.TrimRight(frontendURL, "/"), order.ID)
			}

			paystackResp, err := paystackClient.InitializeTransaction(c.Request.Context(), *req.Email, order.Total, ref, callbackURL)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"code": "payment_initialization_failed",
						"message": err.Error(),
					},
				})
				return
			}

			// Persist the reference on the order in the database
			if err := repository.SetOrderPaymentReference(pool, order.ID, ref); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"code": "internal_error",
						"message": "Failed to record payment reference",
					},
				})
				return
			}

			order.PaymentReference = &ref

			c.JSON(http.StatusCreated, gin.H{
				"data": gin.H{
					"order": order,
					"checkout_url": paystackResp.Data.AuthorizationURL,
				},
			})
			return
		}

		if emailSender != nil {
			go emailSender.SendOrderConfirmation(order)
		}

		c.JSON(http.StatusCreated, gin.H{
			"data": order,
		})
	}
}

func GetAdminOrdersHandler(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
		status := c.Query("status")

		page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
		if err != nil || page < 1 {
			page = 1
		}

		limit, err := strconv.Atoi(c.DefaultQuery("limit", "12"))
		if err != nil || limit < 1 {
			limit = 12
		}
		if limit > 50 {
			limit = 50
		}

		orders, total, err := repository.GetOrders(pool, status, page, limit)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": gin.H{
					"code": "internal_error",
					"message": "failed to fetch orders",
				},
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"data": orders,
			"page": page,
			"limit": limit,
			"total": total,
		})
	}
}

func GetAdminOrderByIDHandler(pool *pgxpool.Pool) gin.HandlerFunc {
	return func(c *gin.Context) {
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

		c.JSON(http.StatusOK, gin.H{"data": order})
	}
}

func UpdateOrderStatusHandler(pool *pgxpool.Pool) gin.HandlerFunc {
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

		var req models.UpdateOrderStatusRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": gin.H{
					"code": "validation_failed",
					"message": "invalid status; must be pending, confirmed, out_for_delivery, delivered, or cancelled",
				},
			})
			return
		}

		if err := repository.UpdateOrderStatus(pool, orderID, req.Status); err != nil {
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
					"message": "failed to update order status",
				},
			})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"data": gin.H{
				"id": orderID,
				"status": req.Status,
			},
		})
	}
}