package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/wizzy-design/book-corner-api/internal/config"
	"github.com/wizzy-design/book-corner-api/internal/database"
	"github.com/wizzy-design/book-corner-api/internal/email"
	"github.com/wizzy-design/book-corner-api/internal/handlers"
	"github.com/wizzy-design/book-corner-api/internal/middleware"
	"github.com/wizzy-design/book-corner-api/internal/paystack"
	"github.com/wizzy-design/book-corner-api/migrations"
)

func main() {
	var cfg *config.Config
	var err error
	cfg, err = config.Load()

	// Close program if no env variables exist
	if err != nil {
		log.Fatal("Failed to load configuration:", err)
	}

	// Setup database connection pool
	var pool *pgxpool.Pool
	pool, err = database.Connect(cfg.DatabaseURL)
	
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}

	// Cleans up pool connection when main function exits
	defer pool.Close()

	// Execute migrations when server starts up
	if err := database.Migrate(pool, migrations.FS); err != nil {
		log.Fatal("Failed to run database migrations:", err)
	}

	paystackClient := paystack.NewClient(cfg.PaystackSecretKey)
	emailSender := email.NewSender(cfg.ResendAPIKey)
	
	// Start http server
	var router *gin.Engine = gin.Default()
	router.SetTrustedProxies(nil)

	// Middleware
	router.Use(middleware.CORSMiddleware(cfg.AllowedOrigin))

	// Public routes
	router.GET("/health", handlers.HealthCheck(pool))
	router.GET("/books", handlers.GetBooksHandler(pool))
	router.GET("/books/:id", handlers.GetBookByIDHandler(pool))
	router.GET("/tags", handlers.GetTagsHandler(pool))
	router.GET("/quiz/questions", handlers.GetQuizQuestionsHandler(pool))
	router.POST("/quiz/recommend", handlers.RecommendBooksHandler(pool))
	router.POST("/orders", handlers.CreateOrderHandler(pool, paystackClient))
	router.POST("/payments/webhook", handlers.PaymentWebhookHandler(pool, cfg.PaystackSecretKey))
	router.GET("/orders/:id/verify", handlers.VerifyOrderPaymentHandler(pool, paystackClient, emailSender))

	// Protected admin routes
	admin := router.Group("/admin")
	admin.Use(middleware.AuthMiddleware(cfg.JWTSecret))
	{
		admin.GET("/books", handlers.GetAdminBooksHandler(pool))
		admin.GET("/books/lookup", handlers.BookLookupHandler())
		admin.POST("/books", handlers.CreateBookHandler(pool))
		admin.PUT("/books/:id", handlers.UpdateBookHandler(pool))
		admin.DELETE("/books/:id", handlers.DeleteBookHandler(pool))
		admin.PATCH("/books/:id/status", handlers.UpdateBookStatusHandler(pool))
		admin.POST("/tags", handlers.CreateTagHandler(pool))
		admin.PUT("/books/:id/tags", handlers.ReplaceBookTagsHandler(pool))
		admin.GET("orders", handlers.GetAdminOrdersHandler(pool))
		admin.GET("/orders/:id", handlers.GetAdminOrderByIDHandler(pool))
		admin.PATCH("/orders/:id/status", handlers.UpdateOrderStatusHandler(pool))
	}
	router.POST("/admin/login", handlers.AdminLoginHandler(pool, cfg.JWTSecret))

	// Tell router to listen on the port:
	router.Run(":" + cfg.Port)
}