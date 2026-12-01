package config

import "os"

const DefaultDatabaseURL = "postgres://qa:qa@localhost:5433/qa?sslmode=disable"

func Env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func DatabaseURL() string { return Env("DATABASE_URL", DefaultDatabaseURL) }
