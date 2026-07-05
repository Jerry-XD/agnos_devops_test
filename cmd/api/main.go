// Command api is a minimal HTTP API service exposing health, readiness,
// business, and Prometheus metrics endpoints.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/agnos/devops-test/internal/config"
	"github.com/agnos/devops-test/internal/logging"
	"github.com/agnos/devops-test/internal/metrics"
	"github.com/agnos/devops-test/internal/store"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	cfg := config.Load("api")
	log := logging.New(cfg.ServiceName, cfg.Env, cfg.LogLevel)
	db := store.New()

	// ready flips to true once startup work is done and back to false during
	// shutdown, so the readiness probe drains traffic before the pod dies.
	var ready atomic.Bool
	ready.Store(true)

	mux := http.NewServeMux()

	// Liveness: process is up. Kept dependency-free so a slow dependency never
	// triggers a restart loop.
	mux.HandleFunc("/health", metrics.InstrumentHandler("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))

	// Readiness: safe to receive traffic.
	mux.HandleFunc("/ready", metrics.InstrumentHandler("/ready", func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "draining"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	}))

	// Business endpoint: list records (also lets you observe the worker's writes).
	mux.HandleFunc("/records", metrics.InstrumentHandler("/records", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, db.List())
	}))

	mux.Handle("/metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Graceful shutdown on SIGTERM (sent by Kubernetes on pod termination).
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	go func() {
		log.Info("api listening", "addr", cfg.Addr())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	log.Info("shutdown signal received, draining")
	ready.Store(false) // fail readiness so the LB stops sending new requests

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", "err", err)
	}
	log.Info("stopped")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
