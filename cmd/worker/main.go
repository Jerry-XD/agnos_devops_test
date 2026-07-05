// Command worker is a background service that periodically refreshes the
// UpdatedAt timestamp of today's records. It exposes /health and /metrics so
// Kubernetes probes and Prometheus can watch it, and updates a
// last-success gauge that drives the "stalled worker" alert.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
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
	cfg := config.Load("worker")
	log := logging.New(cfg.ServiceName, cfg.Env, cfg.LogLevel)
	db := store.New()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// hasRun flips true after the first successful job so readiness reflects
	// that the worker is actually doing work, not merely that the process is up.
	var hasRun atomic.Bool

	// Health/metrics server so the worker Deployment gets real probes instead of
	// exec hacks. Liveness = process up; readiness = it has run at least once.
	metrics.WorkerLastSuccessTimestamp.Set(0)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		if !hasRun.Load() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.Handle("/metrics", promhttp.Handler())
	srv := &http.Server{Addr: cfg.Addr(), Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("worker http server error", "err", err)
			os.Exit(1)
		}
	}()

	log.Info("worker started", "interval", cfg.WorkerInterval.String())
	runJob(log, db) // run once immediately so we don't wait a full interval
	hasRun.Store(true)

	ticker := time.NewTicker(cfg.WorkerInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("shutdown signal received, stopping worker")
			shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
			_ = srv.Shutdown(shutdownCtx)
			cancel()
			log.Info("stopped")
			return
		case <-ticker.C:
			runJob(log, db)
		}
	}
}

// runJob executes one iteration of the worker's task and records metrics.
func runJob(log *slog.Logger, db *store.Store) {
	start := time.Now()
	n := db.TouchToday()
	metrics.WorkerRunsTotal.WithLabelValues("success").Inc()
	metrics.WorkerRecordsUpdated.Set(float64(n))
	metrics.WorkerLastSuccessTimestamp.SetToCurrentTime()
	log.Info("worker job completed",
		"records_updated", n,
		"duration_ms", time.Since(start).Milliseconds(),
	)
}
