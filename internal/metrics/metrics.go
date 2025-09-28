package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"net/http"
)

// Registry wraps Prometheus collectors used by the service.
type Registry struct {
	reg *prometheus.Registry

	targetUp              *prometheus.GaugeVec
	targetState           *prometheus.GaugeVec
	targetLatency         *prometheus.HistogramVec
	checkErrors           *prometheus.CounterVec
	lastCheckTimestamp    *prometheus.GaugeVec
	consecutiveFailures   *prometheus.GaugeVec
	consecutiveSuccess    *prometheus.GaugeVec
}

// NewRegistry creates and registers collectors.
func NewRegistry() *Registry {
	r := prometheus.NewRegistry()
	m := &Registry{
		reg: r,
		targetUp: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "lightmon_target_up",
			Help: "Whether the target is up (healthy|degraded).",
		}, []string{"name", "type"}),
		targetState: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "lightmon_target_state",
			Help: "State of the target: 0 unknown,1 healthy,2 degraded,3 down",
		}, []string{"name", "type"}),
		targetLatency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "lightmon_target_latency_seconds",
			Help:    "Latency of last probe (seconds).",
			Buckets: []float64{0.02, 0.05, 0.1, 0.2, 0.5, 1, 2},
		}, []string{"name", "type"}),
		checkErrors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "lightmon_check_errors_total",
			Help: "Total number of probe errors (transport/protocol).",
		}, []string{"name", "type"}),
		lastCheckTimestamp: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "lightmon_last_check_timestamp",
			Help: "Unix timestamp of last check for the target.",
		}, []string{"name", "type"}),
		consecutiveFailures: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "lightmon_consecutive_failures",
			Help: "Number of consecutive failures.",
		}, []string{"name", "type"}),
		consecutiveSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "lightmon_consecutive_success",
			Help: "Number of consecutive successes.",
		}, []string{"name", "type"}),
	}

	r.MustRegister(m.targetUp, m.targetState, m.targetLatency, m.checkErrors, m.lastCheckTimestamp, m.consecutiveFailures, m.consecutiveSuccess)
	return m
}

// Handler returns an http.Handler for /metrics.
func (r *Registry) Handler() http.Handler { return promhttp.HandlerFor(r.reg, promhttp.HandlerOpts{}) }

// Record updates metrics for a target.
func (r *Registry) Record(name, ttype string, state int, up bool, latencySeconds float64, ts float64, consFail, consSucc int, errorOccurred bool) {
	labels := prometheus.Labels{"name": name, "type": ttype}
	if up {
		r.targetUp.With(labels).Set(1)
	} else {
		r.targetUp.With(labels).Set(0)
	}
	r.targetState.With(labels).Set(float64(state))
	if latencySeconds >= 0 {
		r.targetLatency.With(labels).Observe(latencySeconds)
	}
	r.lastCheckTimestamp.With(labels).Set(ts)
	r.consecutiveFailures.With(labels).Set(float64(consFail))
	r.consecutiveSuccess.With(labels).Set(float64(consSucc))
	if errorOccurred {
		r.checkErrors.With(labels).Inc()
	}
}

