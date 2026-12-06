// Command radosgw-exporter is a Prometheus exporter for Ceph RGW that surfaces
// metrics the native ceph-exporter does not: per-bucket/user/account storage
// usage, quotas and account (IAM) limits, via the RGW Admin Ops API (go-ceph).
// Data is collected in the background and served from the last snapshot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/fitbeard/radosgw-exporter/internal/buildinfo"
	"github.com/fitbeard/radosgw-exporter/internal/collector"
	"github.com/fitbeard/radosgw-exporter/internal/config"
	"github.com/fitbeard/radosgw-exporter/internal/rgw"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		logger.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	if cfg.ShowVersion {
		fmt.Println(buildinfo.String())
		os.Exit(0)
	}

	if err := run(logger, cfg); err != nil {
		logger.Error("exporter exited", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger, cfg *config.Config) error {
	logger.Info("starting radosgw-exporter",
		"version", buildinfo.Version,
		"commit", buildinfo.Commit,
		"date", buildinfo.Date,
	)

	client, err := rgw.NewClient(cfg)
	if err != nil {
		return err
	}

	// Use a bare registry: no Go runtime (go_*) or process (process_*) metrics,
	// so the output is exclusively RGW metrics.
	registry := prometheus.NewRegistry()

	cols, resetters := buildCollectors(cfg, client, logger)
	for _, c := range cols {
		logger.Info("collector enabled", "collector", c.Name())
	}
	exporter := collector.NewExporter(cols, resetters, client.Observer(), cfg.CollectInterval, cfg.CollectTimeout, logger)
	registry.MustRegister(exporter)

	// Start background collection; it refreshes the served snapshot on the
	// collect interval until the process is signalled to stop.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		exporter.Run(ctx)
	}()

	mux := http.NewServeMux()
	mux.Handle(cfg.TelemetryPath, promhttp.HandlerFor(registry, promhttp.HandlerOpts{
		ErrorHandling: promhttp.ContinueOnError,
	}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !exporter.Ready() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("not ready"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		path := html.EscapeString(cfg.TelemetryPath)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>radosgw-exporter</title></head>` +
			`<body><h1>radosgw-exporter</h1><p><a href="` + path + `">Metrics</a></p></body></html>`))
	})

	srv := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "address", cfg.ListenAddress, "path", cfg.TelemetryPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		select {
		case <-runDone:
		case <-shutdownCtx.Done():
		}
		return err
	case err := <-errCh:
		stop()
		<-runDone
		return err
	}
}

// buildCollectors assembles the enabled collectors from configuration, plus any
// per-cycle caches the Exporter must reset.
func buildCollectors(cfg *config.Config, client *rgw.Client, logger *slog.Logger) ([]collector.Collector, []collector.Resetter) {
	// Shared per-cycle caches so heavy listings are fetched at most once even
	// when multiple collectors consume them.
	bucketCache := collector.NewBucketCache(client)
	userCache := collector.NewUserCache(client, cfg.Collectors.Users, logger)

	var (
		cols           []collector.Collector
		resetters      []collector.Resetter
		useBucketCache bool
		useUserCache   bool
	)
	if cfg.Collectors.Buckets {
		cols = append(cols, collector.NewBucketsCollector(bucketCache, cfg.BucketMinSizeBytes, cfg.BucketMinObjects))
		useBucketCache = true
	}
	if cfg.Collectors.Users {
		cols = append(cols, collector.NewUsersCollector(userCache))
		useUserCache = true
	}
	if cfg.Collectors.Accounts {
		cols = append(cols, collector.NewAccountsCollector(client, bucketCache, userCache, cfg.Collectors.Users, cfg.ExtraAccountIDs, logger))
		useBucketCache = true
		useUserCache = true
	}
	if useBucketCache {
		resetters = append(resetters, bucketCache)
	}
	if useUserCache {
		resetters = append(resetters, userCache)
	}
	return cols, resetters
}
