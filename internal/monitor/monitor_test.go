package monitor

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MarzouguiAhmed9/service-health-checker/internal/config"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/metrics"
)

func ptr[T any](v T) *T { return &v }

func newHTTPTarget(name string, url string, exp []int) config.TargetConfig {
	return config.TargetConfig{
		Name:             name,
		Type:             config.TargetHTTP,
		URL:              url,
		Method:           "GET",
		ExpectedStatus:   exp,
		Interval:         100 * time.Millisecond,
		Timeout:          500 * time.Millisecond,
		FailureThreshold: 1,
		SuccessThreshold: 1,
		Enabled:          ptr(true),
	}
}

func TestHTTPSuccess(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	mgr := NewManager()
	cfg := newHTTPTarget("ok", ts.URL, []int{200})
	if err := mgr.AddTarget(cfg); err != nil { t.Fatalf("add: %v", err) }
	reg := metrics.NewRegistry()
	if err := mgr.PerformOneCheck("ok", reg); err != nil { t.Fatalf("check: %v", err) }
	st, err := mgr.GetTarget("ok")
	if err != nil { t.Fatalf("get: %v", err) }
	if st.State != StateHealthy { t.Fatalf("expected healthy got %d", st.State) }
}

func TestHTTPFailure(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer ts.Close()

	mgr := NewManager()
	cfg := newHTTPTarget("bad", ts.URL, []int{200}) // expect 200 only
	if err := mgr.AddTarget(cfg); err != nil { t.Fatalf("add: %v", err) }
	reg := metrics.NewRegistry()
	if err := mgr.PerformOneCheck("bad", reg); err != nil { t.Fatalf("check: %v", err) }
	st, _ := mgr.GetTarget("bad")
	if st.State != StateDown { t.Fatalf("expected down got %d", st.State) }
	if st.ConsecutiveFail != 1 { t.Fatalf("expected 1 fail got %d", st.ConsecutiveFail) }
}

func TestTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatalf("listen: %v", err) }
	defer ln.Close()
	// accept loop once
	go func() { conn, _ := ln.Accept(); if conn != nil { _ = conn.Close() } }()

	mgr := NewManager()
	cfg := config.TargetConfig{
		Name:             "tcp1",
		Type:             config.TargetTCP,
		Address:          ln.Addr().String(),
		Interval:         100 * time.Millisecond,
		Timeout:          500 * time.Millisecond,
		FailureThreshold: 1,
		SuccessThreshold: 1,
		Enabled:          ptr(true),
	}
	if err := mgr.AddTarget(cfg); err != nil { t.Fatalf("add: %v", err) }
	reg := metrics.NewRegistry()
	if err := mgr.PerformOneCheck("tcp1", reg); err != nil { t.Fatalf("check: %v", err) }
	st, _ := mgr.GetTarget("tcp1")
	if st.State != StateHealthy { t.Fatalf("expected healthy got %d", st.State) }
}

func TestStateTransitions(t *testing.T) {
	var success bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if success {
			w.WriteHeader(200)
		} else {
			w.WriteHeader(500)
		}
	}))
	defer ts.Close()

	mgr := NewManager()
	cfg := config.TargetConfig{
		Name:             "svc",
		Type:             config.TargetHTTP,
		URL:              ts.URL,
		Method:           "GET",
		ExpectedStatus:   []int{200},
		Interval:         50 * time.Millisecond,
		Timeout:          500 * time.Millisecond,
		FailureThreshold: 2,
		SuccessThreshold: 2,
		Enabled:          ptr(true),
	}
	if err := mgr.AddTarget(cfg); err != nil { t.Fatalf("add: %v", err) }
	reg := metrics.NewRegistry()

	// First failure
	if err := mgr.PerformOneCheck("svc", reg); err != nil { t.Fatalf("check1: %v", err) }
	st, _ := mgr.GetTarget("svc")
	if st.State != StateUnknown { t.Fatalf("expected unknown after first fail got %d", st.State) }
	// Second failure -> down
	if err := mgr.PerformOneCheck("svc", reg); err != nil { t.Fatalf("check2: %v", err) }
	st, _ = mgr.GetTarget("svc")
	if st.State != StateDown { t.Fatalf("expected down got %d", st.State) }

	// Now recover
	success = true
	if err := mgr.PerformOneCheck("svc", reg); err != nil { t.Fatalf("check3: %v", err) }
	st, _ = mgr.GetTarget("svc")
	if st.State != StateDegraded { t.Fatalf("expected degraded during recovery got %d", st.State) }
	if err := mgr.PerformOneCheck("svc", reg); err != nil { t.Fatalf("check4: %v", err) }
	st, _ = mgr.GetTarget("svc")
	if st.State != StateHealthy { t.Fatalf("expected healthy got %d", st.State) }
}

