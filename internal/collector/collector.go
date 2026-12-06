// Package collector implements the Prometheus collectors for the RGW exporter.
//
// Collection is decoupled from scraping: a background loop (Run) refreshes all
// data from RGW every collect interval and stores the rendered metrics, and the
// Prometheus scrape (Collect) replays the last stored snapshot instantly. This
// bounds RGW load by the collect interval rather than by scrape frequency or
// the number of Prometheus replicas, and lets a slow or failing RGW degrade to
// stale-but-served data instead of scrape timeouts.
package collector

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/fitbeard/radosgw-exporter/internal/buildinfo"
	"github.com/fitbeard/radosgw-exporter/internal/rgw"
)

const namespace = "radosgw"

// Collector scrapes one data domain from RGW and emits its metrics.
type Collector interface {
	// Name is the stable, lower-case collector name (used as a label).
	Name() string
	// Scrape collects metrics, sending them on ch. A non-nil error marks the
	// collector as failed for this cycle but must not panic.
	Scrape(ctx context.Context, ch chan<- prometheus.Metric) error
}

// Resetter is implemented by per-cycle caches (e.g. BucketCache, UserCache)
// that the Exporter invalidates at the start of every collection cycle.
type Resetter interface{ Reset() }

// collectorState holds the last successfully rendered metrics for a collector,
// plus the outcome of the most recent attempt.
type collectorState struct {
	metrics     []prometheus.Metric
	lastOK      bool
	lastSuccess time.Time
	lastDur     float64
}

// Exporter runs the background collection loop and serves the last snapshot.
type Exporter struct {
	collectors []Collector
	resetters  []Resetter
	obs        *rgw.Observer
	interval   time.Duration
	timeout    time.Duration
	logger     *slog.Logger

	ready atomic.Bool

	mu     sync.RWMutex
	states map[string]*collectorState

	buildInfo      *prometheus.Desc
	up             *prometheus.Desc
	collectorOK    *prometheus.Desc
	collectorDur   *prometheus.Desc
	collectorAge   *prometheus.Desc
	reqDuration    *prometheus.Desc
	reqErrors      *prometheus.Desc
	reqSlowdown    *prometheus.Desc
	reqLastSuccess *prometheus.Desc
}

// NewExporter builds an Exporter.
func NewExporter(collectors []Collector, resetters []Resetter, obs *rgw.Observer, interval, timeout time.Duration, logger *slog.Logger) *Exporter {
	if logger == nil {
		logger = slog.Default()
	}
	return &Exporter{
		collectors: collectors,
		resetters:  resetters,
		obs:        obs,
		interval:   interval,
		timeout:    timeout,
		logger:     logger,
		states:     make(map[string]*collectorState),

		buildInfo: prometheus.NewDesc(prometheus.BuildFQName(namespace, "exporter", "build_info"),
			"Build metadata for radosgw-exporter.", []string{"version", "commit", "goversion"}, nil),
		up: prometheus.NewDesc(prometheus.BuildFQName(namespace, "", "up"),
			"Whether the most recent collection cycle succeeded for all enabled collectors (1) or any failed (0).", nil, nil),
		collectorOK: prometheus.NewDesc(prometheus.BuildFQName(namespace, "collector", "success"),
			"Whether a collector's most recent collection attempt succeeded (1) or failed (0).", []string{"collector"}, nil),
		collectorDur: prometheus.NewDesc(prometheus.BuildFQName(namespace, "collector", "duration_seconds"),
			"Duration of a collector's most recent collection attempt.", []string{"collector"}, nil),
		collectorAge: prometheus.NewDesc(prometheus.BuildFQName(namespace, "collector", "last_success_age_seconds"),
			"Seconds since a collector last collected successfully (-1 if never). Non-zero means the served data is stale.", []string{"collector"}, nil),
		reqDuration: prometheus.NewDesc(prometheus.BuildFQName(namespace, "rgw", "request_duration_seconds"),
			"Duration of the last admin request, by operation.", []string{"op"}, nil),
		reqErrors: prometheus.NewDesc(prometheus.BuildFQName(namespace, "rgw", "request_errors_total"),
			"Total admin request errors, by operation and reason.", []string{"op", "reason"}, nil),
		reqSlowdown: prometheus.NewDesc(prometheus.BuildFQName(namespace, "rgw", "slowdown_total"),
			"Total admin requests that received a SlowDown (503) response, by operation.", []string{"op"}, nil),
		reqLastSuccess: prometheus.NewDesc(prometheus.BuildFQName(namespace, "rgw", "request_last_success_timestamp_seconds"),
			"Unix timestamp of the last successful admin request, by operation.", []string{"op"}, nil),
	}
}

// Ready reports whether the initial collection cycle has completed.
func (e *Exporter) Ready() bool {
	return e.ready.Load()
}

// Run collects immediately, then refreshes every interval until ctx is done.
func (e *Exporter) Run(ctx context.Context) {
	e.collectOnce(ctx)
	e.ready.Store(true)

	t := time.NewTicker(e.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.collectOnce(ctx)
		}
	}
}

// collectOnce refreshes every collector once. On a collector error its previous
// metrics are retained (stale-serve); only a success replaces them.
func (e *Exporter) collectOnce(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, e.timeout)
	defer cancel()

	for _, r := range e.resetters {
		r.Reset()
	}

	var wg sync.WaitGroup
	for _, c := range e.collectors {
		wg.Add(1)
		go func(c Collector) {
			defer wg.Done()
			start := time.Now()
			metrics, err := gather(ctx, c)
			dur := time.Since(start).Seconds()

			e.mu.Lock()
			st := e.states[c.Name()]
			if st == nil {
				st = &collectorState{}
				e.states[c.Name()] = st
			}
			st.lastDur = dur
			if err != nil {
				st.lastOK = false
				e.logger.Warn("collector failed; serving previous data", "collector", c.Name(), "err", err)
			} else {
				st.lastOK = true
				st.lastSuccess = time.Now()
				st.metrics = metrics
			}
			e.mu.Unlock()
		}(c)
	}
	wg.Wait()
}

// gather runs a collector's Scrape and collects everything it emits into a slice.
func gather(ctx context.Context, c Collector) ([]prometheus.Metric, error) {
	ch := make(chan prometheus.Metric, 256)
	var metrics []prometheus.Metric
	done := make(chan struct{})
	go func() {
		for m := range ch {
			metrics = append(metrics, m)
		}
		close(done)
	}()
	err := c.Scrape(ctx, ch)
	close(ch)
	<-done
	return metrics, err
}

// Describe implements prometheus.Collector.
func (e *Exporter) Describe(ch chan<- *prometheus.Desc) {
	ch <- e.buildInfo
	ch <- e.up
	ch <- e.collectorOK
	ch <- e.collectorDur
	ch <- e.collectorAge
	ch <- e.reqDuration
	ch <- e.reqErrors
	ch <- e.reqSlowdown
	ch <- e.reqLastSuccess
}

// Collect implements prometheus.Collector by replaying the last snapshot.
func (e *Exporter) Collect(ch chan<- prometheus.Metric) {
	now := time.Now()

	ch <- prometheus.MustNewConstMetric(
		e.buildInfo,
		prometheus.GaugeValue,
		1,
		buildinfo.Version,
		buildinfo.Commit,
		buildinfo.GoVersion(),
	)

	e.mu.RLock()
	allOK := len(e.states) > 0
	for name, st := range e.states {
		for _, m := range st.metrics {
			ch <- m
		}
		ch <- prometheus.MustNewConstMetric(e.collectorOK, prometheus.GaugeValue, b2f(st.lastOK), name)
		ch <- prometheus.MustNewConstMetric(e.collectorDur, prometheus.GaugeValue, st.lastDur, name)
		age := -1.0
		if !st.lastSuccess.IsZero() {
			age = now.Sub(st.lastSuccess).Seconds()
		}
		ch <- prometheus.MustNewConstMetric(e.collectorAge, prometheus.GaugeValue, age, name)
		if !st.lastOK {
			allOK = false
		}
	}
	e.mu.RUnlock()

	ch <- prometheus.MustNewConstMetric(e.up, prometheus.GaugeValue, b2f(allOK))

	if e.obs == nil {
		return
	}
	snap := e.obs.Snapshot()
	for op, d := range snap.Duration {
		ch <- prometheus.MustNewConstMetric(e.reqDuration, prometheus.GaugeValue, d, op)
	}
	for k, n := range snap.Errors {
		ch <- prometheus.MustNewConstMetric(e.reqErrors, prometheus.CounterValue, float64(n), k.Op, k.Reason)
	}
	for op, n := range snap.Slowdown {
		ch <- prometheus.MustNewConstMetric(e.reqSlowdown, prometheus.CounterValue, float64(n), op)
	}
	for op, ts := range snap.LastSuccess {
		ch <- prometheus.MustNewConstMetric(e.reqLastSuccess, prometheus.GaugeValue, ts, op)
	}
}
