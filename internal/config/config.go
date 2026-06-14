package config

import "os"

type Config struct {
	Addr        string
	Store       string
	DatabaseURL string
	KafkaBrokers string
	AutoMigrate bool
}

func Load() Config {
	cfg := Config{
		Addr:        env("ADDR", "127.0.0.1:8080"),
		Store:       env("STORE", "memory"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		KafkaBrokers: os.Getenv("KAFKA_BROKERS"),
		AutoMigrate: env("AUTO_MIGRATE", "true") == "true",
	}
	if cfg.DatabaseURL != "" {
		cfg.Store = "postgres"
	}
	return cfg
}

func env(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
