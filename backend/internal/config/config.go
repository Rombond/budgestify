// Package config reads the server settings from environment variables, after loading an optional .env file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
)

// Config holds the server settings. Secrets read from .env (PLAID_*) stay in the environment and are never logged.
type Config struct {
	// Addr is the listen address, from BUDGESTIFY_ADDR (default ":8080").
	Addr string
	// DatabaseURL is "sqlite:<path>" for now, from BUDGESTIFY_DATABASE_URL (default "sqlite:data/budgestify.db").
	DatabaseURL string
}

// Load reads the .env file named by BUDGESTIFY_ENV_FILE (default ".env", missing is fine) without overriding
// variables already set, then builds the Config.
func Load() (Config, error) {
	envFile := getenv("BUDGESTIFY_ENV_FILE", ".env")
	if err := godotenv.Load(envFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("load %s: %w", envFile, err)
	}
	return Config{
		Addr:        getenv("BUDGESTIFY_ADDR", ":8080"),
		DatabaseURL: getenv("BUDGESTIFY_DATABASE_URL", "sqlite:data/budgestify.db"),
	}, nil
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
