package config

import (
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	DatabaseURL string
	Port        string
	JWTSecret   string
	PaystackSecretKey   string
	UploadDir string
	AllowedOrigin string
	FrontendURL   string
	ResendAPIKey string
	GoogleBooksAPIKey string
	AdminEmail string
}

func Load() (*Config, error) {
	err := godotenv.Load() // Loads the .env file

	if err != nil {
		log.Println("Warning: .env file not found, using environment variables")
	}

	config := &Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		Port: os.Getenv("PORT"),
		JWTSecret: os.Getenv("JWT_SECRET"),
		PaystackSecretKey: os.Getenv("PAYSTACK_SECRET_KEY"),
		UploadDir: os.Getenv("UPLOAD_DIR"),
		AllowedOrigin: os.Getenv("ALLOWED_ORIGIN"),
		FrontendURL:   os.Getenv("FRONTEND_URL"),
		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
		GoogleBooksAPIKey: os.Getenv("GOOGLE_BOOKS_API_KEY"),
		AdminEmail: os.Getenv("ADMIN_EMAIL"),
	}

	if config.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is required")
	}

	if config.JWTSecret == "" {
		return nil, fmt.Errorf("JWT_SECRET environment variable is required")
	}
	
	if config.PaystackSecretKey == "" {
		return nil, fmt.Errorf("PAYSTACK_SECRET_KEY environment variable is required")
	}

	if config.FrontendURL == "" {
		config.FrontendURL = config.AllowedOrigin
	}

	return config, nil
}