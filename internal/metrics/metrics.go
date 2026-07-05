// Package metrics defines Prometheus collectors for the API and worker and the
// HTTP middleware that records request latency and error rate.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// ---- API metrics -----------------------------------------------------------

// RequestDuration is a histogram of HTTP request latency (seconds), labelled by
// method, route and status class. Use it for latency SLOs and error-rate alerts.
var RequestDuration = promauto.NewHistogramVec(
	prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency in seconds.",
		Buckets: prometheus.DefBuckets, // 5ms..10s
	},
	[]string{"method", "route", "status"},
)

// RequestsTotal counts HTTP requests, labelled by status code so error rate is
// derivable: rate(http_requests_total{status=~"5.."}[5m]).
var RequestsTotal = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total HTTP requests processed.",
	},
	[]string{"method", "route", "status"},
)

// ---- Worker metrics --------------------------------------------------------

// WorkerRunsTotal counts worker job executions by outcome (success|error).
var WorkerRunsTotal = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "worker_runs_total",
		Help: "Total worker job executions by result.",
	},
	[]string{"result"},
)

// WorkerLastSuccessTimestamp is the unix time of the last successful run. A
// stalled-worker alert fires when time() - this exceeds an interval budget.
var WorkerLastSuccessTimestamp = promauto.NewGauge(
	prometheus.GaugeOpts{
		Name: "worker_last_success_timestamp_seconds",
		Help: "Unix timestamp of the last successful worker run.",
	},
)

// WorkerRecordsUpdated tracks how many records the last run touched.
var WorkerRecordsUpdated = promauto.NewGauge(
	prometheus.GaugeOpts{
		Name: "worker_records_updated",
		Help: "Number of records updated by the most recent worker run.",
	},
)

// InstrumentHandler wraps an http.Handler to record latency and request counts.
// route is the fixed label (not the raw path) to keep cardinality bounded.
func InstrumentHandler(route string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		status := strconv.Itoa(rec.status)
		RequestDuration.WithLabelValues(r.Method, route, status).Observe(time.Since(start).Seconds())
		RequestsTotal.WithLabelValues(r.Method, route, status).Inc()
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}
