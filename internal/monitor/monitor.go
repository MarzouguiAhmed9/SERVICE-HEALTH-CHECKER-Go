package monitor

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/MarzouguiAhmed9/service-health-checker/internal/config"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/metrics"
)

// State enumeration.
const (
	StateUnknown = 0
	StateHealthy = 1
	StateDegraded = 2
	StateDown    = 3
)

// TargetStatus holds runtime state for a target.
type TargetStatus struct {
	Name               string            `json:"name"`
	Type               string            `json:"type"`
	State              int               `json:"state"`
	LatencyMS          float64           `json:"latency_ms"`
	LastCheck          time.Time         `json:"last_check"`
	LastTransition     time.Time         `json:"last_transition"`
	ConsecutiveSuccess int               `json:"consecutive_success"`
	ConsecutiveFail    int               `json:"consecutive_fail"`
	Message            string            `json:"message"`
	Tags               map[string]string `json:"tags"`

	cfg config.TargetConfig
	client *http.Client // only for HTTP targets
}

// clone for safe reading.
func (ts *TargetStatus) clone() TargetStatus {
	c := *ts
	// map copy
	if ts.Tags != nil {
		c.Tags = map[string]string{}
		for k, v := range ts.Tags { c.Tags[k] = v }
	}
	return c
}

// Manager orchestrates targets.
type Manager struct {
	mu      sync.RWMutex
	targets map[string]*TargetStatus
	wg      sync.WaitGroup
}

func NewManager() *Manager { return &Manager{targets: map[string]*TargetStatus{}} }

// AddTarget registers a target (must not be started already).
func (m *Manager) AddTarget(cfg config.TargetConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.targets[cfg.Name]; exists {
		return fmt.Errorf("target %s already exists", cfg.Name)
	}
	var client *http.Client
	if cfg.Type == string(config.TargetHTTP) {
		tr := &http.Transport{ // minimal transport customization
			TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.SkipTLSVerify}, // #nosec G402
		}
		client = &http.Client{Transport: tr, Timeout: cfg.Timeout}
		if !cfg.AllowRedirects {
			client.CheckRedirect = func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }
		}
	}
	st := &TargetStatus{
		Name:           cfg.Name,
		Type:           string(cfg.Type),
		State:          StateUnknown,
		LastTransition: time.Now(),
		Tags:           cfg.Tags,
		cfg:            cfg,
		client:         client,
	}
	m.targets[cfg.Name] = st
	return nil
}

// StartAll begins monitoring goroutines for all targets.
func (m *Manager) StartAll(ctx context.Context, reg *metrics.Registry) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.targets {
		m.wg.Add(1)
		go m.runTarget(ctx, t, reg)
	}
}

func (m *Manager) runTarget(ctx context.Context, ts *TargetStatus, reg *metrics.Registry) {
	defer m.wg.Done()
	// Add jitter ±10% to interval
	base := ts.cfg.Interval
	randSrc := rand.New(rand.NewSource(time.Now().UnixNano()))
	immediateFirst := true
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if immediateFirst {
			immediateFirst = false
		} else {
			jitterFrac := 1 + (randSrc.Float64()*0.2 - 0.1)
			wait := time.Duration(float64(base) * jitterFrac)
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		m.performCheck(ts, reg)
	}
}

func (m *Manager) performCheck(ts *TargetStatus, reg *metrics.Registry) {
	start := time.Now()
	ok, message := m.doProbe(ts)
	latency := time.Since(start)
	m.mu.Lock()
	prevState := ts.State
	// update counters & state machine
	if ok {
		ts.ConsecutiveSuccess++
		ts.ConsecutiveFail = 0
		if ts.ConsecutiveSuccess >= ts.cfg.SuccessThreshold {
			if ts.State != StateHealthy {
				ts.State = StateHealthy
				ts.LastTransition = time.Now()
			}
		} else {
			// recovering stage
			if ts.State == StateDown || ts.State == StateDegraded || ts.State == StateUnknown {
				if ts.State != StateDegraded {
					ts.State = StateDegraded
					ts.LastTransition = time.Now()
				}
			}
		}
	} else {
		// failure path
		if ts.ConsecutiveSuccess > 0 { // recovering resets
			// no special action
		}
		ts.ConsecutiveSuccess = 0
		ts.ConsecutiveFail++
		if ts.ConsecutiveFail >= ts.cfg.FailureThreshold {
			if ts.State != StateDown {
				ts.State = StateDown
				ts.LastTransition = time.Now()
			}
		} else if ts.State == StateHealthy { // degrade from healthy
			if ts.State != StateDegraded {
				ts.State = StateDegraded
				ts.LastTransition = time.Now()
			}
		}
	}
	// Common fields
	if ok {
		ts.Message = "OK"
		if message != "" { ts.Message = message }
	} else {
		if message == "" { message = "probe failed" }
		ts.Message = message
	}
	if latency < 0 { latency = 0 }
	ts.LatencyMS = float64(latency.Microseconds()) / 1000.0
	ts.LastCheck = time.Now()
	stateNow := ts.State
	conFail := ts.ConsecutiveFail
	conSucc := ts.ConsecutiveSuccess
	name := ts.Name
	typeStr := ts.Type
	m.mu.Unlock()

	// metrics update outside lock (Record uses its own sync via prometheus) but we pass snapshot values.
	up := stateNow == StateHealthy || stateNow == StateDegraded
	reg.Record(name, typeStr, stateNow, up, latency.Seconds(), float64(time.Now().Unix()), conFail, conSucc, !ok)

	if prevState != stateNow {
		log.Printf("target %s transitioned %d -> %d", name, prevState, stateNow)
	}
}

// doProbe executes the actual network operation.
func (m *Manager) doProbe(ts *TargetStatus) (bool, string) {
	cfg := ts.cfg
	switch config.TargetType(ts.Type) {
	case config.TargetHTTP:
		return m.httpProbe(ts, cfg)
	case config.TargetTCP:
		return m.tcpProbe(cfg)
	default:
		return false, "unsupported target type"
	}
}

func (m *Manager) httpProbe(ts *TargetStatus, cfg config.TargetConfig) (bool, string) {
	if ts.client == nil {
		return false, "http client not initialized"
	}
	req, err := http.NewRequest(cfg.Method, cfg.URL, nil)
	if err != nil {
		return false, err.Error()
	}
	for k, v := range cfg.Headers { req.Header.Set(k, v) }
	resp, err := ts.client.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	for _, code := range cfg.ExpectedStatus {
		if resp.StatusCode == code {
			return true, fmt.Sprintf("status %d", resp.StatusCode)
		}
	}
	return false, fmt.Sprintf("unexpected status %d", resp.StatusCode)
}

func (m *Manager) tcpProbe(cfg config.TargetConfig) (bool, string) {
	dialer := net.Dialer{Timeout: cfg.Timeout}
	conn, err := dialer.Dial("tcp", cfg.Address)
	if err != nil {
		return false, err.Error()
	}
	_ = conn.Close()
	return true, "connected"
}

// Wait blocks until all goroutines exit.
func (m *Manager) Wait() { m.wg.Wait() }

// Snapshot returns all target statuses.
func (m *Manager) Snapshot() []TargetStatus {
	m.mu.RLock(); defer m.mu.RUnlock()
	res := make([]TargetStatus, 0, len(m.targets))
	for _, t := range m.targets { res = append(res, t.clone()) }
	return res
}

// Summary counts.
type Summary struct {
	Total    int       `json:"total"`
	Healthy  int       `json:"healthy"`
	Degraded int       `json:"degraded"`
	Down     int       `json:"down"`
	Unknown  int       `json:"unknown"`
	Timestamp time.Time `json:"timestamp"`
}

// BuildSummary builds aggregated summary.
func (m *Manager) BuildSummary() Summary {
	items := m.Snapshot()
	s := Summary{Timestamp: time.Now()}
	for _, t := range items {
		s.Total++
		switch t.State {
		case StateHealthy:
			s.Healthy++
		case StateDegraded:
			s.Degraded++
		case StateDown:
			s.Down++
		case StateUnknown:
			s.Unknown++
		}
	}
	return s
}

// GetTarget returns a single target status by name.
func (m *Manager) GetTarget(name string) (TargetStatus, error) {
	m.mu.RLock(); defer m.mu.RUnlock()
	t, ok := m.targets[name]
	if !ok { return TargetStatus{}, errors.New("not found") }
	return t.clone(), nil
}

// PerformOneCheck triggers an immediate probe for the named target (primarily for tests) without waiting for its ticker.
func (m *Manager) PerformOneCheck(name string, reg *metrics.Registry) error {
	m.mu.RLock()
	ts, ok := m.targets[name]
	m.mu.RUnlock()
	if !ok { return fmt.Errorf("target %s not found", name) }
	m.performCheck(ts, reg)
	return nil
}
