package config

import (
	"errors"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port          string
	DatabaseURL   string
	JWTSecret     string
	JWTExpiration int
	AIServiceURL  string
	AIRankToken   string
	DemoMode      bool
	FirebaseKey   string
	SupabaseURL   string
	SupabaseKey   string
	MaxUploadSize int64
}

var App *Config

func Load() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using environment variables")
	}

	jwtExp, _ := strconv.Atoi(getEnv("JWT_EXPIRATION_HOURS", "24"))
	maxUpload, _ := strconv.ParseInt(getEnv("MAX_UPLOAD_SIZE_MB", "10"), 10, 64)
	if maxUpload <= 0 || maxUpload > 25 {
		maxUpload = 10
	}

	App = &Config{
		Port:          getEnv("PORT", "8080"),
		DatabaseURL:   getEnv("DATABASE_URL", ""),
		JWTSecret:     os.Getenv("JWT_SECRET"),
		JWTExpiration: jwtExp,
		AIServiceURL:  getEnv("AI_SERVICE_URL", "http://localhost:5001"),
		AIRankToken:   os.Getenv("AI_RANK_TOKEN"),
		DemoMode:      strings.EqualFold(os.Getenv("DEMO_MODE"), "true"),
		FirebaseKey:   getEnv("FIREBASE_SERVER_KEY", ""),
		SupabaseURL:   getEnv("SUPABASE_URL", ""),
		SupabaseKey:   getEnv("SUPABASE_SERVICE_KEY", ""),
		MaxUploadSize: maxUpload * 1024 * 1024,
	}
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

// ValidateJWT prevents the API and token helpers from signing with missing or example keys.
func ValidateJWT() error {
	if App == nil || len(strings.TrimSpace(App.JWTSecret)) < 32 || strings.Contains(App.JWTSecret, "change-this-to-") || App.JWTSecret == "urgence-sang-super-secret-key-change-in-prod" {
		return errors.New("JWT_SECRET must be a private random key of at least 32 characters")
	}
	if App.JWTExpiration <= 0 || App.JWTExpiration > 168 {
		return errors.New("JWT_EXPIRATION_HOURS must be between 1 and 168")
	}
	return nil
}
