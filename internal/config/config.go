package config

import "os"

type Config struct {
	ServiceName   string
	ServiceVersion string
	DeploymentEnv string
	DatabaseURL   string
	RedisAddr     string
	OTLPEndpoint  string
	JWTSecret     string
	Port          string
}

func Load() *Config {
	return &Config{
		ServiceName:    getEnv("SERVICE_NAME", "messages-api"),
		ServiceVersion: getEnv("SERVICE_VERSION", "0.1.0"),
		DeploymentEnv:  getEnv("DEPLOYMENT_ENV", "local"),
		DatabaseURL:    getEnv("DATABASE_URL", "postgres://appuser:apppass@localhost:5432/messages"),
		RedisAddr:      getEnv("REDIS_ADDR", "localhost:6379"),
		OTLPEndpoint:   getEnv("OTLP_ENDPOINT", "http://localhost:4318"),
		JWTSecret:      getEnv("JWT_SECRET", "supersecret"),
		Port:           getEnv("PORT", "8080"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
