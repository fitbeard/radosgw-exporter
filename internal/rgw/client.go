// Package rgw wraps the Ceph RGW Admin Ops API client (go-ceph) with retry on
// RGW "SlowDown" (503) responses and lightweight per-operation telemetry. The
// go-ceph rgw/admin package is pure Go (no cgo/librados): it speaks the HTTP
// Admin Ops API and signs requests with AWS SigV4.
package rgw

import (
	"context"
	"crypto/tls"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/ceph/go-ceph/rgw/admin"

	"github.com/fitbeard/radosgw-exporter/internal/config"
)

const (
	defaultMaxIdleConns        = 32
	defaultMaxIdleConnsPerHost = 16
)

// Client is a resilient wrapper around *admin.API used by the collectors.
type Client struct {
	api         *admin.API
	obs         *Observer
	maxAttempts int
	backoff     time.Duration
}

// NewClient constructs a Client from the exporter configuration.
func NewClient(cfg *config.Config) (*Client, error) {
	var transport *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = dt.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.MaxIdleConns = defaultMaxIdleConns
	transport.MaxIdleConnsPerHost = defaultMaxIdleConnsPerHost
	if cfg.Insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in via config
	}
	httpClient := &http.Client{Timeout: cfg.HTTPTimeout, Transport: transport}
	return newClientWithHTTPClient(cfg, httpClient)
}

func newClientWithHTTPClient(cfg *config.Config, httpClient *http.Client) (*Client, error) {
	// go-ceph appends the admin entry point itself; it expects the base URL.
	api, err := admin.New(cfg.Endpoint, cfg.AccessKey, cfg.SecretKey, httpClient)
	if err != nil {
		return nil, err
	}
	maxAttempts := cfg.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	return &Client{api: api, obs: newObserver(), maxAttempts: maxAttempts, backoff: cfg.RetryBackoff}, nil
}

// Observer exposes the telemetry recorder for metric emission.
func (c *Client) Observer() *Observer { return c.obs }

// do runs fn with jittered exponential backoff on SlowDown and records
// telemetry under op.
func (c *Client) do(ctx context.Context, op string, fn func() error) error {
	backoff := c.backoff
	var err error
	for attempt := 1; attempt <= c.maxAttempts; attempt++ {
		start := time.Now()
		err = fn()
		c.obs.observe(op, time.Since(start), err)
		if err == nil || !isSlowDown(err) || attempt == c.maxAttempts {
			return err
		}
		if wait := jitteredBackoff(backoff); wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
		backoff *= 2
	}
	return err
}

// jitteredBackoff applies equal jitter in [d/2, d) to avoid synchronized retry
// storms across concurrent workers.
func jitteredBackoff(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	half := d / 2
	if half == 0 {
		return d
	}
	return half + time.Duration(rand.Int64N(int64(half))) //nolint:gosec // non-cryptographic retry jitter
}

// ListBucketsWithStat lists all buckets with their stats (single admin call).
func (c *Client) ListBucketsWithStat(ctx context.Context) ([]admin.Bucket, error) {
	var out []admin.Bucket
	err := c.do(ctx, "list_buckets", func() (e error) {
		out, e = c.api.ListBucketsWithStat(ctx)
		return
	})
	return out, err
}

// GetUsers lists all user IDs (via the metadata API).
func (c *Client) GetUsers(ctx context.Context) (*[]string, error) {
	var out *[]string
	err := c.do(ctx, "list_users", func() (e error) {
		out, e = c.api.GetUsers(ctx)
		return
	})
	return out, err
}

// GetUser returns a single user (optionally with stats).
func (c *Client) GetUser(ctx context.Context, user admin.User) (admin.User, error) {
	var out admin.User
	err := c.do(ctx, "get_user", func() (e error) {
		out, e = c.api.GetUser(ctx, user)
		return
	})
	return out, err
}

// GetAccount returns a single account by ID.
func (c *Client) GetAccount(ctx context.Context, id string) (admin.Account, error) {
	var out admin.Account
	err := c.do(ctx, "get_account", func() (e error) {
		out, e = c.api.GetAccount(ctx, id)
		return
	})
	return out, err
}
