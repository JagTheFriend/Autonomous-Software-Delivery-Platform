// Package observability wires OpenTelemetry tracing and Prometheus metrics.
package observability

import (
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics owns the application's Prometheus registry and instruments.
type Metrics struct {
	registry      *prometheus.Registry
	httpRequests  *prometheus.CounterVec
	httpDuration  *prometheus.HistogramVec
	stageJobs     *prometheus.CounterVec
	stageDuration *prometheus.HistogramVec
	llmCostMicros prometheus.Counter
}

func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()
	m := &Metrics{
		registry: reg,
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "asdp_http_requests_total",
			Help: "Total HTTP requests by method, route and status.",
		}, []string{"method", "route", "status"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "asdp_http_request_duration_seconds",
			Help:    "HTTP request latency.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		stageJobs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "asdp_stage_jobs_total",
			Help: "Pipeline stage jobs by stage and outcome.",
		}, []string{"stage", "outcome"}),
		stageDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "asdp_stage_job_duration_seconds",
			Help:    "Pipeline stage job duration.",
			Buckets: []float64{0.1, 0.5, 1, 5, 10, 30, 60, 120, 300, 600},
		}, []string{"stage"}),
		llmCostMicros: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "asdp_llm_cost_micros_total",
			Help: "Cumulative LLM spend in micro-USD.",
		}),
	}
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.httpRequests,
		m.httpDuration,
		m.stageJobs,
		m.stageDuration,
		m.llmCostMicros,
	)
	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) ObserveHTTP(method, route string, status int, seconds float64) {
	if m == nil {
		return
	}
	m.httpRequests.WithLabelValues(method, route, fmt.Sprint(status)).Inc()
	m.httpDuration.WithLabelValues(method, route).Observe(seconds)
}

func (m *Metrics) ObserveJob(stage int, d time.Duration, failed bool) {
	if m == nil {
		return
	}
	label := fmt.Sprint(stage)
	outcome := "success"
	if failed {
		outcome = "failed"
	}
	m.stageJobs.WithLabelValues(label, outcome).Inc()
	m.stageDuration.WithLabelValues(label).Observe(d.Seconds())
}

func (m *Metrics) AddLLMCost(micros int64) {
	if m == nil || micros <= 0 {
		return
	}
	m.llmCostMicros.Add(float64(micros))
}
