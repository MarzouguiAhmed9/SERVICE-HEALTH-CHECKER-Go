package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/MarzouguiAhmed9/service-health-checker/internal/metrics"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/monitor"
)

var (
	version = "dev"
	commit  = "none"
	buildTime = "unknown"
)

// SetBuildInfo optionally sets build info from main.
func SetBuildInfo(v, c, bt string) { version, commit, buildTime = v, c, bt }

// New constructs an http.Handler exposing service endpoints.
func New(mgr *monitor.Manager, reg *metrics.Registry) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, mgr.BuildSummary())
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		statuses := mgr.Snapshot()
		// transform to API objects with string state
		out := make([]map[string]interface{}, 0, len(statuses))
		for _, s := range statuses {
			out = append(out, map[string]interface{}{
				"name": s.Name,
				"type": s.Type,
				"state": stateString(s.State),
				"latency_ms": s.LatencyMS,
				"last_check": s.LastCheck,
				"last_transition": s.LastTransition,
				"consecutive_success": s.ConsecutiveSuccess,
				"consecutive_fail": s.ConsecutiveFail,
				"message": s.Message,
				"tags": s.Tags,
			})
		}
		writeJSON(w, http.StatusOK, out)
	})

	mux.Handle("/metrics", reg.Handler())

	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"version": version,
			"commit": commit,
			"build_time": buildTime,
			"server_time": time.Now().UTC().Format(time.RFC3339),
		})
	})

	return mux
}

func stateString(s int) string {
	switch s {
	case monitor.StateHealthy:
		return "healthy"
	case monitor.StateDegraded:
		return "degraded"
	case monitor.StateDown:
		return "down"
	case monitor.StateUnknown:
		fallthrough
	default:
		return "unknown"
	}
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

