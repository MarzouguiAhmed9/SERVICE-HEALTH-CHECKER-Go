package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Listen            string        `yaml:"listen"`
	ReadHeaderTimeout time.Duration `yaml:"read_header_timeout"`
	ReadTimeout       time.Duration `yaml:"read_timeout"`
	WriteTimeout      time.Duration `yaml:"write_timeout"`
	IdleTimeout       time.Duration `yaml:"idle_timeout"`
	GracefulTimeout   time.Duration `yaml:"graceful_timeout"`
}

// TargetType enumerated string for target kinds.
type TargetType string

const (
	TargetHTTP TargetType = "http"
	TargetTCP  TargetType = "tcp"
)

// TargetConfig defines one monitoring target.
type TargetConfig struct {
	Name             string            `yaml:"name"`
	Type             TargetType        `yaml:"type"`
	URL              string            `yaml:"url"`
	Address          string            `yaml:"address"`
	Method           string            `yaml:"method"`
	Headers          map[string]string `yaml:"headers"`
	ExpectedStatus   []int             `yaml:"expected_status"`
	AllowRedirects   bool              `yaml:"allow_redirects"`
	SkipTLSVerify    bool              `yaml:"skip_tls_verify"`
	Interval         time.Duration     `yaml:"interval"`
	Timeout          time.Duration     `yaml:"timeout"`
	FailureThreshold int               `yaml:"failure_threshold"`
	SuccessThreshold int               `yaml:"success_threshold"`
	Enabled          *bool             `yaml:"enabled"`
	Tags             map[string]string `yaml:"tags"`
}

// EnabledValue returns the effective enabled flag (default true when omitted).
func (t TargetConfig) EnabledValue() bool {
	if t.Enabled == nil {
		return true
	}
	return *t.Enabled
}

// Config root.
type Config struct {
	Server  ServerConfig   `yaml:"server"`
	Targets []TargetConfig `yaml:"targets"`
}

// Default constants.
const (
	defaultListen           = ":8080"
	defaultInterval         = 30 * time.Second
	defaultTimeout          = 4 * time.Second
	defaultFailureThreshold = 3
	defaultSuccessThreshold = 2
	defaultMethod           = "GET"
)

// Load reads and normalizes a configuration file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	if err := cfg.normalize(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) normalize() error {
	if c.Server.Listen == "" {
		c.Server.Listen = defaultListen
	}
	if c.Server.ReadHeaderTimeout == 0 {
		c.Server.ReadHeaderTimeout = 5 * time.Second
	}
	if c.Server.ReadTimeout == 0 {
		c.Server.ReadTimeout = 15 * time.Second
	}
	if c.Server.WriteTimeout == 0 {
		c.Server.WriteTimeout = 15 * time.Second
	}
	if c.Server.IdleTimeout == 0 {
		c.Server.IdleTimeout = 60 * time.Second
	}
	if c.Server.GracefulTimeout == 0 {
		c.Server.GracefulTimeout = 20 * time.Second
	}
	seen := map[string]struct{}{}
	for i := range c.Targets {
		t := &c.Targets[i]
		if t.Name == "" {
			return errors.New("target name required")
		}
		if _, exists := seen[t.Name]; exists {
			return fmt.Errorf("duplicate target name: %s", t.Name)
		}
		seen[t.Name] = struct{}{}
		if t.Type == "" {
			return fmt.Errorf("target %s: type required", t.Name)
		}
		if t.Type != TargetHTTP && t.Type != TargetTCP {
			return fmt.Errorf("target %s: unsupported type %s", t.Name, t.Type)
		}
		if t.Type == TargetHTTP && t.URL == "" {
			return fmt.Errorf("target %s: url required for http type", t.Name)
		}
		if t.Type == TargetTCP && t.Address == "" {
			return fmt.Errorf("target %s: address required for tcp type", t.Name)
		}
		if t.Method == "" {
			t.Method = defaultMethod
		}
		if t.ExpectedStatus == nil || len(t.ExpectedStatus) == 0 {
			// default to 200
			t.ExpectedStatus = []int{200}
		}
		if t.Interval <= 0 {
			t.Interval = defaultInterval
		}
		if t.Timeout <= 0 {
			t.Timeout = defaultTimeout
		}
		if t.Timeout > t.Interval {
			// Avoid impossible schedule.
			t.Timeout = t.Interval - 100*time.Millisecond
			if t.Timeout <= 0 {
				t.Timeout = defaultTimeout
			}
		}
		if t.FailureThreshold <= 0 {
			t.FailureThreshold = defaultFailureThreshold
		}
		if t.SuccessThreshold <= 0 {
			t.SuccessThreshold = defaultSuccessThreshold
		}
		if t.Headers == nil {
			t.Headers = map[string]string{}
		}
		if t.Tags == nil {
			t.Tags = map[string]string{}
		}
		// enabled default handled by EnabledValue helper
	}
	return nil
}
