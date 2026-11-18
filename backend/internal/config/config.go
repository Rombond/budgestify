// Package config reads the server settings from environment variables, after loading an optional .env file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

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
	if err := loadEnvFile(getenv("BUDGESTIFY_ENV_FILE", ".env")); err != nil {
		return Config{}, err
	}
	return Config{
		Addr:        getenv("BUDGESTIFY_ADDR", ":8080"),
		DatabaseURL: getenv("BUDGESTIFY_DATABASE_URL", "sqlite:data/budgestify.db"),
	}, nil
}

// loadEnvFile loads path into the environment. Its errors never quote the file: godotenv's parse errors include
// the rest of the file, secrets included, so they are replaced by the line number of the first bad line.
func loadEnvFile(path string) error {
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}
	vars, err := godotenv.UnmarshalBytes(body)
	if err != nil {
		if line := badLine(string(body)); line > 0 {
			return fmt.Errorf("load %s: malformed env file (line %d)", path, line)
		}
		return fmt.Errorf("load %s: malformed env file", path)
	}
	for k, v := range vars {
		if _, set := os.LookupEnv(k); !set {
			if err := os.Setenv(k, v); err != nil {
				return fmt.Errorf("load %s: set %s: %w", path, k, err)
			}
		}
	}
	return nil
}

// badLine is the 1-based number of the line where parsing first fails (the shortest failing prefix), or 0.
func badLine(body string) int {
	lines := strings.Split(body, "\n")
	for i := range lines {
		if _, err := godotenv.Unmarshal(strings.Join(lines[:i+1], "\n") + "\n"); err != nil {
			return i + 1
		}
	}
	return 0
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
