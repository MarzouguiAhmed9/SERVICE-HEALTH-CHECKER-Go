package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MarzouguiAhmed9/service-health-checker/internal/config"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/metrics"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/monitor"
	"github.com/MarzouguiAhmed9/service-health-checker/internal/server"
)

var (
	version   = "dev"
	commit    = "none"
	buildTime = "unknown"
)

func main() {
	var cfgPath string
	flag.StringVar(&cfgPath, "config", "config.yaml", "Path to configuration file")
	flag.Parse()

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr := monitor.NewManager()
	met := metrics.NewRegistry()

	// Register targets and start routines.
	for _, t := range cfg.Targets {
		if !t.EnabledValue() { // skip disabled
			continue
		}
		if err := mgr.AddTarget(t); err != nil {
			log.Fatalf("add target %s: %v", t.Name, err)
		}
	}
	mgr.StartAll(ctx, met)

	// Build HTTP server.
	h := server.New(mgr, met)
	server.SetBuildInfo(version, commit, buildTime)

	srv := &http.Server{
		Addr:              cfg.Server.Listen,
		Handler:           h,
		ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout,
		ReadTimeout:       cfg.Server.ReadTimeout,
		WriteTimeout:      cfg.Server.WriteTimeout,
		IdleTimeout:       cfg.Server.IdleTimeout,
	}

	// Signal handling.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	shutdownDone := make(chan struct{})
	go func() {
		s := <-sigCh
		log.Printf("received signal %s: initiating shutdown", s)
		shutdownCtx, cancelFn := context.WithTimeout(context.Background(), cfg.Server.GracefulTimeout)
		defer cancelFn()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("http server shutdown error: %v", err)
		}
		// Cancel manager context to stop goroutines.
		cancel()
		mgr.Wait()
		close(shutdownDone)
	}()

	log.Printf("listening on %s", cfg.Server.Listen)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
	<-shutdownDone
	log.Printf("shutdown complete at %s", time.Now().Format(time.RFC3339))
}
