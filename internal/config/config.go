// Package config loads exporter configuration from flags and environment
// variables. Every flag has an environment-variable fallback so the exporter is
// equally comfortable on a CLI or in a container.
package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the fully-resolved exporter configuration.
type Config struct {
	// ShowVersion prints build version information and exits.
	ShowVersion bool

	// RGW Admin Ops API.
	Endpoint    string // base RGW URL, e.g. http://rgw.example.com:8080
	AccessKey   string
	SecretKey   string
	Insecure    bool // skip TLS verification
	HTTPTimeout time.Duration

	// Resilience: retry admin requests that fail with RGW "SlowDown" (503).
	MaxAttempts  int           // total attempts per request (>=1)
	RetryBackoff time.Duration // initial backoff, doubled each retry

	// Web server.
	ListenAddress string
	TelemetryPath string

	// Background collection: data is refreshed on CollectInterval in the
	// background and the last snapshot is served instantly to Prometheus, so
	// RGW load is bounded by CollectInterval, not by scrape frequency.
	CollectInterval time.Duration
	CollectTimeout  time.Duration // bounds one background collection cycle

	// Enabled collectors.
	Collectors CollectorSet

	// Cardinality control for the per-bucket collector: a bucket is only
	// emitted as its own time series when it is at or above BOTH thresholds.
	// Per-user and per-account aggregates are always emitted.
	BucketMinSizeBytes uint64
	BucketMinObjects   uint64

	// Explicit account IDs to always scrape, in addition to those discovered
	// from users. Useful for accounts that own buckets but have no users yet.
	ExtraAccountIDs []string
}

// CollectorSet records which collectors are enabled.
type CollectorSet struct {
	Buckets  bool
	Users    bool
	Accounts bool
}

const (
	defaultListen    = ":9242"
	defaultTelemetry = "/metrics"
)

// Load parses args (typically os.Args[1:]) with environment fallbacks and
// returns a validated Config.
func Load(args []string) (*Config, error) {
	var envErrs []error
	recordErr := func(err error) {
		if err != nil {
			envErrs = append(envErrs, err)
		}
	}

	defInsecure, err := envBool("RADOSGW_INSECURE_SKIP_VERIFY", false)
	recordErr(err)
	defHTTPTO, err := envDuration("RADOSGW_HTTP_TIMEOUT", 30*time.Second)
	recordErr(err)
	defAttempts, err := envIntFallback([]string{"RADOSGW_MAX_ATTEMPTS", "RGW_MAX_ATTEMPTS"}, 3)
	recordErr(err)
	defBackoff, err := envDurationFallback([]string{"RADOSGW_RETRY_BACKOFF", "RGW_RETRY_BACKOFF"}, 200*time.Millisecond)
	recordErr(err)
	defInterval, err := envDuration("COLLECT_INTERVAL", 60*time.Second)
	recordErr(err)
	defCollectTO, err := envDuration("COLLECT_TIMEOUT", 55*time.Second)
	recordErr(err)
	defMinSize, err := envUint64("BUCKETS_MIN_SIZE_BYTES", 0)
	recordErr(err)
	defMinObjs, err := envUint64("BUCKETS_MIN_OBJECTS", 0)
	recordErr(err)

	fs := flag.NewFlagSet("radosgw-exporter", flag.ContinueOnError)

	var (
		showVersion = fs.Bool("version", false, "Print version information and exit.")

		endpoint  = fs.String("rgw.endpoint", env("RADOSGW_ENDPOINT", ""), "RGW base URL (e.g. http://rgw:8080). [RADOSGW_ENDPOINT]")
		accessKey = fs.String("rgw.access-key", env("RADOSGW_ACCESS_KEY", ""), "RGW admin access key. [RADOSGW_ACCESS_KEY]")
		secretKey = fs.String("rgw.secret-key", env("RADOSGW_SECRET_KEY", ""), "RGW admin secret key. [RADOSGW_SECRET_KEY]")
		insecure  = fs.Bool("rgw.insecure-skip-verify", defInsecure, "Skip TLS certificate verification. [RADOSGW_INSECURE_SKIP_VERIFY]")
		httpTO    = fs.Duration("rgw.http-timeout", defHTTPTO, "Per-request HTTP timeout to the Admin Ops API. [RADOSGW_HTTP_TIMEOUT]")
		attempts  = fs.Int("rgw.max-attempts", defAttempts, "Total attempts per admin request; retries only RGW SlowDown (503). [RADOSGW_MAX_ATTEMPTS]")
		backoff   = fs.Duration("rgw.retry-backoff", defBackoff, "Initial SlowDown retry backoff, doubled each retry. [RADOSGW_RETRY_BACKOFF]")

		listen    = fs.String("web.listen-address", env("WEB_LISTEN_ADDRESS", defaultListen), "Address to expose metrics on. [WEB_LISTEN_ADDRESS]")
		telemetry = fs.String("web.telemetry-path", env("WEB_TELEMETRY_PATH", defaultTelemetry), "Path under which to expose metrics. [WEB_TELEMETRY_PATH]")

		interval  = fs.Duration("collect.interval", defInterval, "How often to refresh RGW data in the background. [COLLECT_INTERVAL]")
		collectTO = fs.Duration("collect.timeout", defCollectTO, "Overall timeout for one background collection cycle. [COLLECT_TIMEOUT]")

		cEnabled = fs.String("collectors.enabled", env("COLLECTORS_ENABLED", "buckets,users,accounts"),
			"Comma-separated collectors to enable: buckets,users,accounts. [COLLECTORS_ENABLED]")

		minSize = fs.Uint64("buckets.min-size-bytes", defMinSize, "Only emit per-bucket series for buckets >= this size. [BUCKETS_MIN_SIZE_BYTES]")
		minObjs = fs.Uint64("buckets.min-objects", defMinObjs, "Only emit per-bucket series for buckets with >= this many objects. [BUCKETS_MIN_OBJECTS]")

		accounts = fs.String("accounts.extra-ids", env("ACCOUNTS_EXTRA_IDS", ""), "Comma-separated account IDs to always scrape. [ACCOUNTS_EXTRA_IDS]")
	)

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	if *showVersion {
		return &Config{ShowVersion: true}, nil
	}

	if len(envErrs) > 0 {
		return nil, envErrs[0]
	}

	collectors, err := parseCollectors(*cEnabled)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Endpoint:           strings.TrimRight(*endpoint, "/"),
		AccessKey:          *accessKey,
		SecretKey:          *secretKey,
		Insecure:           *insecure,
		HTTPTimeout:        *httpTO,
		MaxAttempts:        *attempts,
		RetryBackoff:       *backoff,
		ListenAddress:      *listen,
		TelemetryPath:      *telemetry,
		CollectInterval:    *interval,
		CollectTimeout:     *collectTO,
		Collectors:         collectors,
		BucketMinSizeBytes: *minSize,
		BucketMinObjects:   *minObjs,
		ExtraAccountIDs:    splitCSV(*accounts),
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.Endpoint == "" {
		return fmt.Errorf("rgw.endpoint (RADOSGW_ENDPOINT) is required")
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return fmt.Errorf("rgw.access-key and rgw.secret-key are required")
	}
	if !c.Collectors.Buckets && !c.Collectors.Users && !c.Collectors.Accounts {
		return fmt.Errorf("no collectors enabled: set --collectors.enabled")
	}
	if c.HTTPTimeout <= 0 {
		return fmt.Errorf("rgw.http-timeout must be > 0")
	}
	if c.MaxAttempts < 1 {
		return fmt.Errorf("rgw.max-attempts must be >= 1")
	}
	if c.RetryBackoff < 0 {
		return fmt.Errorf("rgw.retry-backoff must be >= 0")
	}
	if c.CollectInterval <= 0 {
		return fmt.Errorf("collect.interval must be > 0")
	}
	if c.CollectTimeout <= 0 {
		return fmt.Errorf("collect.timeout must be > 0")
	}
	if !strings.HasPrefix(c.TelemetryPath, "/") {
		return fmt.Errorf("web.telemetry-path must start with '/'")
	}
	return nil
}

func parseCollectors(s string) (CollectorSet, error) {
	var set CollectorSet
	for _, c := range splitCSV(s) {
		switch strings.ToLower(c) {
		case "buckets":
			set.Buckets = true
		case "users":
			set.Users = true
		case "accounts":
			set.Accounts = true
		default:
			return CollectorSet{}, fmt.Errorf("unknown collector %q (valid: buckets, users, accounts)", c)
		}
	}
	return set, nil
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envBool(key string, def bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def, fmt.Errorf("invalid %s=%q: %w", key, v, err)
	}
	return b, nil
}

func envIntFallback(keys []string, def int) (int, error) {
	for _, key := range keys {
		v, ok := os.LookupEnv(key)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return def, fmt.Errorf("invalid %s=%q: %w", key, v, err)
		}
		return n, nil
	}
	return def, nil
}

func envUint64(key string, def uint64) (uint64, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		return def, fmt.Errorf("invalid %s=%q: %w", key, v, err)
	}
	return n, nil
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	return envDurationFallback([]string{key}, def)
}

func envDurationFallback(keys []string, def time.Duration) (time.Duration, error) {
	for _, key := range keys {
		v, ok := os.LookupEnv(key)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		d, err := time.ParseDuration(v)
		if err != nil {
			return def, fmt.Errorf("invalid %s=%q: %w", key, v, err)
		}
		return d, nil
	}
	return def, nil
}
