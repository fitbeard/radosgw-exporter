package rgw

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ceph/go-ceph/rgw/admin"

	"github.com/fitbeard/radosgw-exporter/internal/config"
)

type handlerRoundTripper struct {
	handler http.Handler
}

func (h handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec.Result(), nil
}

func newTestClient(t *testing.T, handler http.HandlerFunc, maxAttempts int, backoff time.Duration) *Client {
	t.Helper()
	cfg := &config.Config{
		Endpoint:     "http://rgw.test",
		AccessKey:    "test-access",
		SecretKey:    "test-secret",
		HTTPTimeout:  5 * time.Second,
		MaxAttempts:  maxAttempts,
		RetryBackoff: backoff,
	}
	httpClient := &http.Client{
		Timeout:   cfg.HTTPTimeout,
		Transport: handlerRoundTripper{handler: handler},
	}
	c, err := newClientWithHTTPClient(cfg, httpClient)
	if err != nil {
		t.Fatalf("newClientWithHTTPClient: %v", err)
	}
	return c
}

func TestClientFixtureEndpoints(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/admin/bucket":
			_, _ = w.Write([]byte(`[
				{
					"bucket": "photos",
					"owner": "RGW00000000000000001",
					"num_shards": 11,
					"usage": {
						"rgw.main": {
							"size": 2048,
							"size_actual": 4096,
							"num_objects": 3
						}
					},
					"bucket_quota": {
						"enabled": true,
						"max_size": 1073741824,
						"max_objects": -1
					}
				}
			]`))
		case "/admin/metadata/user":
			_, _ = w.Write([]byte(`["alice","$oidc$sub-1"]`))
		case "/admin/user":
			_, _ = w.Write([]byte(`{
				"user_id": "alice",
				"display_name": "Alice",
				"suspended": 0,
				"max_buckets": 1000,
				"stats": {
					"size": 1024,
					"num_objects": 2
				},
				"user_quota": {
					"enabled": true,
					"max_size": 5368709120,
					"max_objects": 10000
				},
				"bucket_quota": {
					"enabled": false,
					"max_size": -1,
					"max_objects": -1
				}
			}`))
		case "/admin/account":
			_, _ = w.Write([]byte(`{
				"id": "RGW00000000000000001",
				"name": "acme",
				"tenant": "prod",
				"max_users": 100,
				"max_roles": 50,
				"max_groups": 20,
				"max_buckets": 500,
				"max_access_keys": 4,
				"quota": {
					"enabled": true,
					"max_size": 10737418240,
					"max_objects": 50000
				},
				"bucket_quota": {
					"enabled": false,
					"max_size": -1,
					"max_objects": -1
				}
			}`))
		default:
			http.NotFound(w, r)
		}
	}

	client := newTestClient(t, handler, 3, time.Millisecond)
	ctx := context.Background()

	buckets, err := client.ListBucketsWithStat(ctx)
	if err != nil {
		t.Fatalf("ListBucketsWithStat: %v", err)
	}
	if len(buckets) != 1 || buckets[0].Bucket != "photos" || *buckets[0].Usage.RgwMain.Size != 2048 {
		t.Fatalf("unexpected buckets: %+v", buckets)
	}

	uids, err := client.GetUsers(ctx)
	if err != nil {
		t.Fatalf("GetUsers: %v", err)
	}
	if uids == nil || len(*uids) != 2 || (*uids)[1] != "$oidc$sub-1" {
		t.Fatalf("unexpected uids: %+v", uids)
	}

	withStats := true
	user, err := client.GetUser(ctx, admin.User{ID: "alice", GenerateStat: &withStats})
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if user.ID != "alice" || *user.Stat.Size != 1024 {
		t.Fatalf("unexpected user: %+v", user)
	}

	acc, err := client.GetAccount(ctx, "RGW00000000000000001")
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Name != "acme" || acc.Tenant != "prod" || *acc.MaxUsers != 100 || !*acc.Quota.Enabled {
		t.Fatalf("unexpected account: %+v", acc)
	}

	snap := client.Observer().Snapshot()
	for _, op := range []string{"list_buckets", "list_users", "get_user", "get_account"} {
		if _, ok := snap.LastSuccess[op]; !ok {
			t.Errorf("expected LastSuccess recorded for %q", op)
		}
		if _, ok := snap.Duration[op]; !ok {
			t.Errorf("expected Duration recorded for %q", op)
		}
	}
	if len(snap.Errors) != 0 {
		t.Errorf("unexpected observer errors: %+v", snap.Errors)
	}
}

func TestClientRetriesSlowDown(t *testing.T) {
	var attempts atomic.Int32
	handler := func(w http.ResponseWriter, _ *http.Request) {
		n := attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"Code":"SlowDown","RequestId":"req-1","HostId":"host-1"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}

	client := newTestClient(t, handler, 3, time.Millisecond)
	buckets, err := client.ListBucketsWithStat(context.Background())
	if err != nil {
		t.Fatalf("expected retry to succeed, got: %v", err)
	}
	if len(buckets) != 0 {
		t.Fatalf("expected empty buckets, got %d", len(buckets))
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}

	snap := client.Observer().Snapshot()
	if got := snap.Slowdown["list_buckets"]; got != 2 {
		t.Errorf("slowdown count = %d, want 2", got)
	}
	if got := snap.Errors[ObsErrKey{Op: "list_buckets", Reason: "slowdown"}]; got != 2 {
		t.Errorf("slowdown error count = %d, want 2", got)
	}
	if _, ok := snap.LastSuccess["list_buckets"]; !ok {
		t.Error("expected LastSuccess after retry succeeded")
	}
}

func TestClientDoesNotRetryNonSlowDown(t *testing.T) {
	var attempts atomic.Int32
	handler := func(w http.ResponseWriter, _ *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"Code":"AccessDenied","RequestId":"req-1","HostId":"host-1"}`))
	}

	client := newTestClient(t, handler, 3, time.Millisecond)
	_, err := client.GetAccount(context.Background(), "RGW123")
	if err == nil {
		t.Fatal("expected error on 403")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("non-SlowDown error should not be retried: got %d attempts", got)
	}
	snap := client.Observer().Snapshot()
	if got := snap.Errors[ObsErrKey{Op: "get_account", Reason: "other"}]; got != 1 {
		t.Errorf("other error count = %d, want 1", got)
	}
}
