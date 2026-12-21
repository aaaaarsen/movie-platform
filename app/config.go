package main

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime settings, all taken from environment variables so the
// same container image works in every environment.
type Config struct {
	Port        string
	DatabaseURL string
	Version     string
	DBWait      time.Duration
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func LoadConfig() Config {
	wait := 30
	if v, err := strconv.Atoi(getenv("DB_WAIT_SECONDS", "30")); err == nil && v >= 0 {
		wait = v
	}
	return Config{
		Port:        getenv("PORT", "8081"),
		DatabaseURL: getenv("DATABASE_URL", ""),
		Version:     getenv("APP_VERSION", "dev"),
		DBWait:      time.Duration(wait) * time.Second,
	}
}
