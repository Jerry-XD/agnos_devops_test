// Package config loads runtime configuration from environment variables.
// Every setting has a sane default so the binaries can boot with zero config,
// while each environment (DEV/UAT/PROD) overrides values via env vars / ConfigMap.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds settings shared by the API and worker services.
type Config struct {
	// Env is the deployment environment name: dev | uat | prod.
	Env string
	// ServiceName identifies the process in logs and metrics.
	ServiceName string
	// HTTPPort is the port the API (and worker metrics) listens on.
	HTTPPort int
	// LogLevel is one of: debug | info | warn | error.
	LogLevel string
	// WorkerInterval is how often the worker runs its job.
	WorkerInterval time.Duration
	// ShutdownTimeout bounds graceful shutdown.
	ShutdownTimeout time.Duration
}

// Load reads configuration from the environment for the given service name.
func Load(serviceName string) Config {
	return Config{
		Env:             getString("APP_ENV", "dev"),
		ServiceName:     getString("SERVICE_NAME", serviceName),
		HTTPPort:        getInt("HTTP_PORT", 8080),
		LogLevel:        getString("LOG_LEVEL", "info"),
		WorkerInterval:  getDuration("WORKER_INTERVAL", 30*time.Second),
		ShutdownTimeout: getDuration("SHUTDOWN_TIMEOUT", 15*time.Second),
	}
}

// Addr returns the listen address, e.g. ":8080".
func (c Config) Addr() string { return fmt.Sprintf(":%d", c.HTTPPort) }

func getString(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}
