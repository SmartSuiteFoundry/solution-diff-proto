package config

import (
    "fmt"
    "os"
    "strconv"
    "time"
)

type Config struct {
    ListenAddr      string
    DatabaseURL     string
    ShutdownTimeout time.Duration
}

func Load() (Config, error) {
    cfg := Config{
        ListenAddr:      getenv("SMARTMAN_LISTEN_ADDR", ":8080"),
        DatabaseURL:     getenv("SMARTMAN_DATABASE_URL", "postgres://smartman:smartman@localhost:5432/smartman?sslmode=disable"),
        ShutdownTimeout: secondsFromEnv("SMARTMAN_SHUTDOWN_TIMEOUT_SECONDS", 10),
    }

    if cfg.DatabaseURL == "" {
        return Config{}, fmt.Errorf("SMARTMAN_DATABASE_URL is required")
    }

    return cfg, nil
}

func getenv(key, fallback string) string {
    value := os.Getenv(key)
    if value == "" {
        return fallback
    }
    return value
}

func secondsFromEnv(key string, fallback int) time.Duration {
    raw := os.Getenv(key)
    if raw == "" {
        return time.Duration(fallback) * time.Second
    }

    parsed, err := strconv.Atoi(raw)
    if err != nil || parsed <= 0 {
        return time.Duration(fallback) * time.Second
    }

    return time.Duration(parsed) * time.Second
}
