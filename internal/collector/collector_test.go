package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ceph/go-ceph/rgw/admin"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func u64p(v uint64) *uint64 { return &v }
func i64p(v int64) *int64   { return &v }
func intp(v int) *int       { return &v }
func boolp(v bool) *bool    { return &v }

type fakeRGW struct {
	mu          sync.Mutex
	buckets     []admin.Bucket
	bucketsErr  error
	bucketsHits atomic.Int32

	uids     []string
	uidsErr  error
	uidsHits atomic.Int32

	users    map[string]admin.User
	userErrs map[string]error
	userHits atomic.Int32

	accounts    map[string]admin.Account
	accountErrs map[string]error
	accountHits atomic.Int32
}

func (f *fakeRGW) ListBucketsWithStat(context.Context) ([]admin.Bucket, error) {
	f.bucketsHits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bucketsErr != nil {
		return nil, f.bucketsErr
	}
	return f.buckets, nil
}

func (f *fakeRGW) GetUsers(context.Context) (*[]string, error) {
	f.uidsHits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.uidsErr != nil {
		return nil, f.uidsErr
	}
	cp := append([]string(nil), f.uids...)
	return &cp, nil
}

func (f *fakeRGW) GetUser(_ context.Context, user admin.User) (admin.User, error) {
	f.userHits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.userErrs[user.ID]; ok {
		return admin.User{}, err
	}
	u, ok := f.users[user.ID]
	if !ok {
		return admin.User{}, admin.ErrNoSuchUser
	}
	return u, nil
}

func (f *fakeRGW) GetAccount(_ context.Context, id string) (admin.Account, error) {
	f.accountHits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.accountErrs[id]; ok {
		return admin.Account{}, err
	}
	a, ok := f.accounts[id]
	if !ok {
		return admin.Account{}, errors.New("NoSuchEntity")
	}
	return a, nil
}

type metricSample struct {
	name   string
	labels map[string]string
	value  float64
}

func collectMetrics(t *testing.T, c Collector) ([]metricSample, error) {
	t.Helper()
	raw, err := gather(context.Background(), c)
	return decodeMetrics(t, raw), err
}

func decodeMetrics(t *testing.T, raw []prometheus.Metric) []metricSample {
	t.Helper()
	out := make([]metricSample, 0, len(raw))
	for _, m := range raw {
		var pb dto.Metric
		if err := m.Write(&pb); err != nil {
			t.Fatalf("metric.Write: %v", err)
		}
		labels := make(map[string]string, len(pb.Label))
		for _, lp := range pb.Label {
			labels[lp.GetName()] = lp.GetValue()
		}
		var val float64
		switch {
		case pb.Gauge != nil:
			val = pb.Gauge.GetValue()
		case pb.Counter != nil:
			val = pb.Counter.GetValue()
		}
		// Desc().String() has format `Desc{fqName: "name", ...}`
		out = append(out, metricSample{
			name:   extractFQName(m.Desc().String()),
			labels: labels,
			value:  val,
		})
	}
	return out
}

func extractFQName(desc string) string {
	const prefix = `fqName: "`
	i := 0
	for i+len(prefix) <= len(desc) {
		if desc[i:i+len(prefix)] == prefix {
			start := i + len(prefix)
			for j := start; j < len(desc); j++ {
				if desc[j] == '"' {
					return desc[start:j]
				}
			}
		}
		i++
	}
	return desc
}

func findMetric(t *testing.T, samples []metricSample, name string, wantLabels map[string]string) (float64, bool) {
	t.Helper()
	for _, s := range samples {
		if s.name != name {
			continue
		}
		if len(s.labels) != len(wantLabels) {
			continue
		}
		match := true
		for k, v := range wantLabels {
			if s.labels[k] != v {
				match = false
				break
			}
		}
		if match {
			return s.value, true
		}
	}
	return 0, false
}

func TestBucketsCollectorThresholdsAndMetrics(t *testing.T) {
	fake := &fakeRGW{
		buckets: []admin.Bucket{
			{
				Bucket:    "big-bucket",
				Owner:     "acc-1",
				NumShards: u64p(11),
				Usage: admin.BucketUsage{
					RgwMain: admin.RgwUsage{
						Size:       u64p(5000),
						SizeActual: u64p(8192),
						NumObjects: u64p(20),
					},
				},
				BucketQuota: admin.QuotaSpec{
					Enabled:    boolp(true),
					MaxSize:    i64p(100000),
					MaxObjects: i64p(-1),
				},
			},
			{
				Bucket:    "small-bucket",
				Owner:     "alice",
				NumShards: u64p(1),
				Usage: admin.BucketUsage{
					RgwMain: admin.RgwUsage{
						Size:       u64p(100),
						SizeActual: u64p(4096),
						NumObjects: u64p(2),
					},
				},
			},
		},
	}

	bc := NewBucketCache(fake)
	col := NewBucketsCollector(bc, 1000, 10)

	samples, err := collectMetrics(t, col)
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}

	if v, ok := findMetric(t, samples, "radosgw_buckets_total", nil); !ok || v != 2 {
		t.Errorf("buckets_total = (%v, %v), want 2", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_buckets_emitted", nil); !ok || v != 1 {
		t.Errorf("buckets_emitted = (%v, %v), want 1", v, ok)
	}
	lbl := map[string]string{"bucket": "big-bucket", "owner": "acc-1"}
	if v, ok := findMetric(t, samples, "radosgw_bucket_size_bytes", lbl); !ok || v != 5000 {
		t.Errorf("big-bucket size_bytes = (%v, %v), want 5000", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_bucket_size_actual_bytes", lbl); !ok || v != 8192 {
		t.Errorf("big-bucket size_actual_bytes = (%v, %v), want 8192", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_bucket_quota_max_objects", lbl); !ok || v != -1 {
		t.Errorf("big-bucket quota_max_objects = (%v, %v), want -1", v, ok)
	}
	if _, ok := findMetric(t, samples, "radosgw_bucket_size_bytes", map[string]string{"bucket": "small-bucket", "owner": "alice"}); ok {
		t.Error("small-bucket should have been filtered out by thresholds")
	}
}

func TestUsersCollectorOIDCLabelsAndStandaloneOnly(t *testing.T) {
	fake := &fakeRGW{
		uids: []string{"$oidc$sub-123", "acc-member", "vanished-user"},
		users: map[string]admin.User{
			"$oidc$sub-123": {
				// go-ceph strips the tenant prefix in returned ID; collector must keep requested UID.
				ID:         "sub-123",
				MaxBuckets: intp(1000),
				Suspended:  intp(1),
				Stat: admin.UserStat{
					Size:       u64p(4096),
					NumObjects: u64p(5),
				},
				UserQuota: admin.QuotaSpec{
					Enabled:    boolp(true),
					MaxSize:    i64p(1048576),
					MaxObjects: i64p(100),
				},
			},
			"acc-member": {
				ID:        "acc-member",
				AccountID: "RGW00001",
			},
		},
		userErrs: map[string]error{
			"vanished-user": admin.ErrNoSuchUser,
		},
	}

	uc := NewUserCache(fake, true, discardLogger())
	col := NewUsersCollector(uc)

	samples, err := collectMetrics(t, col)
	if err != nil {
		t.Fatalf("Scrape: %v", err)
	}

	if v, ok := findMetric(t, samples, "radosgw_users_total", nil); !ok || v != 1 {
		t.Errorf("users_total = (%v, %v), want 1", v, ok)
	}
	lbl := map[string]string{"user": "$oidc$sub-123"}
	if v, ok := findMetric(t, samples, "radosgw_user_size_bytes", lbl); !ok || v != 4096 {
		t.Errorf("user_size_bytes = (%v, %v), want 4096", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_user_suspended", lbl); !ok || v != 1 {
		t.Errorf("user_suspended = (%v, %v), want 1", v, ok)
	}
	if _, ok := findMetric(t, samples, "radosgw_user_size_bytes", map[string]string{"user": "acc-member"}); ok {
		t.Error("account member should not be emitted by UsersCollector")
	}
}

func TestAccountsCollectorAggregationAndSharedCaches(t *testing.T) {
	fake := &fakeRGW{
		buckets: []admin.Bucket{
			{
				Bucket: "b1",
				Owner:  "RGW00001",
				Usage:  admin.BucketUsage{RgwMain: admin.RgwUsage{Size: u64p(1000), SizeActual: u64p(4096), NumObjects: u64p(3)}},
			},
			{
				Bucket: "b2",
				Owner:  "RGW00001",
				Usage:  admin.BucketUsage{RgwMain: admin.RgwUsage{Size: u64p(2500), SizeActual: u64p(4096), NumObjects: u64p(7)}},
			},
			{
				Bucket: "standalone-b",
				Owner:  "alice",
				Usage:  admin.BucketUsage{RgwMain: admin.RgwUsage{Size: u64p(999), SizeActual: u64p(4096), NumObjects: u64p(1)}},
			},
		},
		uids: []string{"alice", "member1"},
		users: map[string]admin.User{
			"alice":   {ID: "alice"},
			"member1": {ID: "member1", AccountID: "RGW00001"},
		},
		accounts: map[string]admin.Account{
			"RGW00001": {
				ID:            "RGW00001",
				Name:          "acme",
				Tenant:        "prod",
				MaxUsers:      i64p(50),
				MaxBuckets:    i64p(200),
				MaxRoles:      i64p(10),
				MaxGroups:     i64p(5),
				MaxAccessKeys: i64p(4),
				Quota:         admin.QuotaSpec{Enabled: boolp(true), MaxSize: i64p(100000), MaxObjects: i64p(-1)},
			},
			"RGW00002": {
				ID:     "RGW00002",
				Name:   "empty-extra",
				Tenant: "",
			},
		},
	}

	bc := NewBucketCache(fake)
	uc := NewUserCache(fake, true, discardLogger())
	usersCol := NewUsersCollector(uc)
	accCol := NewAccountsCollector(fake, bc, uc, true, []string{"RGW00002"}, discardLogger())

	if _, err := collectMetrics(t, usersCol); err != nil {
		t.Fatalf("usersCol.Scrape: %v", err)
	}
	samples, err := collectMetrics(t, accCol)
	if err != nil {
		t.Fatalf("accCol.Scrape: %v", err)
	}

	// Shared UserCache must ensure GetUsers was called only ONCE across both collectors.
	if got := fake.uidsHits.Load(); got != 1 {
		t.Errorf("GetUsers calls = %d, want 1 (shared UserCache)", got)
	}
	if got := fake.userHits.Load(); got != 2 {
		t.Errorf("GetUser calls = %d, want 2 (shared UserCache)", got)
	}

	if v, ok := findMetric(t, samples, "radosgw_accounts_total", nil); !ok || v != 2 {
		t.Errorf("accounts_total = (%v, %v), want 2", v, ok)
	}
	lbl1 := map[string]string{"account": "RGW00001", "name": "acme", "tenant": "prod"}
	if v, ok := findMetric(t, samples, "radosgw_account_size_bytes", lbl1); !ok || v != 3500 {
		t.Errorf("account_size_bytes = (%v, %v), want 3500", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_account_size_actual_bytes", lbl1); !ok || v != 8192 {
		t.Errorf("account_size_actual_bytes = (%v, %v), want 8192", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_account_objects", lbl1); !ok || v != 10 {
		t.Errorf("account_objects = (%v, %v), want 10", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_account_buckets", lbl1); !ok || v != 2 {
		t.Errorf("account_buckets = (%v, %v), want 2", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_account_max_users", lbl1); !ok || v != 50 {
		t.Errorf("account_max_users = (%v, %v), want 50", v, ok)
	}
}

func TestAccountsCollectorPropagatesBucketCacheError(t *testing.T) {
	fake := &fakeRGW{
		bucketsErr: errors.New("RGW timeout"),
		uids:       []string{"member1"},
		users:      map[string]admin.User{"member1": {ID: "member1", AccountID: "RGW00001"}},
		accounts:   map[string]admin.Account{"RGW00001": {ID: "RGW00001", Name: "acme"}},
	}

	bc := NewBucketCache(fake)
	uc := NewUserCache(fake, false, discardLogger())
	col := NewAccountsCollector(fake, bc, uc, false, nil, discardLogger())

	if _, err := collectMetrics(t, col); err == nil {
		t.Fatal("expected error when BucketCache fails so Exporter stale-serves instead of zeroing account storage")
	}
}

func TestAccountsCollectorPropagatesGetAccountError(t *testing.T) {
	fake := &fakeRGW{
		uids:        []string{"member1"},
		users:       map[string]admin.User{"member1": {ID: "member1", AccountID: "RGW00001"}},
		accountErrs: map[string]error{"RGW00001": admin.ErrAccessDenied},
	}

	bc := NewBucketCache(fake)
	uc := NewUserCache(fake, false, discardLogger())
	col := NewAccountsCollector(fake, bc, uc, false, nil, discardLogger())

	if _, err := collectMetrics(t, col); err == nil {
		t.Fatal("expected error when GetAccount returns AccessDenied")
	}
}

func TestAccountsCollectorEmptyDiscoveryCached(t *testing.T) {
	fake := &fakeRGW{
		uids:  []string{"alice"},
		users: map[string]admin.User{"alice": {ID: "alice"}},
	}

	bc := NewBucketCache(fake)
	uc := NewUserCache(fake, false, discardLogger())
	col := NewAccountsCollector(fake, bc, uc, false, nil, discardLogger())

	// First cycle discovers 0 accounts.
	if _, err := collectMetrics(t, col); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	bc.Reset()
	uc.Reset()

	// Second cycle within TTL should NOT rescan users even though 0 accounts were found.
	if _, err := collectMetrics(t, col); err != nil {
		t.Fatalf("cycle 2: %v", err)
	}
	if got := fake.uidsHits.Load(); got != 1 {
		t.Errorf("GetUsers hits = %d, want 1 (empty discovery should be cached for TTL)", got)
	}
}

type stubCollector struct {
	name string
	mu   sync.Mutex
	val  float64
	err  error
	desc *prometheus.Desc
}

func (s *stubCollector) Name() string { return s.name }

func (s *stubCollector) Scrape(_ context.Context, ch chan<- prometheus.Metric) error {
	s.mu.Lock()
	val, err := s.val, s.err
	s.mu.Unlock()
	if err != nil {
		return err
	}
	ch <- prometheus.MustNewConstMetric(s.desc, prometheus.GaugeValue, val)
	return nil
}

func TestExporterStaleServeAndReadiness(t *testing.T) {
	stub := &stubCollector{
		name: "test",
		val:  42,
		desc: newGauge("", "test_metric", "Test metric.", nil),
	}

	exp := NewExporter([]Collector{stub}, nil, nil, time.Hour, 5*time.Second, discardLogger())
	if exp.Ready() {
		t.Fatal("expected Ready()=false before Run")
	}

	// Cycle 1: succeeds.
	exp.collectOnce(context.Background())
	exp.ready.Store(true)

	ch := make(chan prometheus.Metric, 64)
	exp.Collect(ch)
	close(ch)
	var raw []prometheus.Metric
	for m := range ch {
		raw = append(raw, m)
	}
	samples := decodeMetrics(t, raw)

	if v, ok := findMetric(t, samples, "radosgw_up", nil); !ok || v != 1 {
		t.Errorf("radosgw_up = (%v, %v), want 1", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_test_metric", nil); !ok || v != 42 {
		t.Errorf("radosgw_test_metric = (%v, %v), want 42", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_collector_success", map[string]string{"collector": "test"}); !ok || v != 1 {
		t.Errorf("collector_success = (%v, %v), want 1", v, ok)
	}
	if v, ok := findMetric(t, samples, "radosgw_exporter_build_info", map[string]string{
		"version":   "dev",
		"commit":    "none",
		"goversion": extractGoVersion(samples),
	}); !ok || v != 1 {
		t.Errorf("build_info missing or != 1")
	}

	// Cycle 2: fails -> must stale-serve previous value (42) and flip up=0.
	stub.mu.Lock()
	stub.err = errors.New("boom")
	stub.val = 999
	stub.mu.Unlock()

	exp.collectOnce(context.Background())

	ch2 := make(chan prometheus.Metric, 64)
	exp.Collect(ch2)
	close(ch2)
	var raw2 []prometheus.Metric
	for m := range ch2 {
		raw2 = append(raw2, m)
	}
	samples2 := decodeMetrics(t, raw2)

	if v, ok := findMetric(t, samples2, "radosgw_up", nil); !ok || v != 0 {
		t.Errorf("radosgw_up after failure = (%v, %v), want 0", v, ok)
	}
	if v, ok := findMetric(t, samples2, "radosgw_collector_success", map[string]string{"collector": "test"}); !ok || v != 0 {
		t.Errorf("collector_success after failure = (%v, %v), want 0", v, ok)
	}
	if v, ok := findMetric(t, samples2, "radosgw_test_metric", nil); !ok || v != 42 {
		t.Errorf("stale metric value = (%v, %v), want 42", v, ok)
	}
	if v, ok := findMetric(t, samples2, "radosgw_collector_last_success_age_seconds", map[string]string{"collector": "test"}); !ok || v < 0 {
		t.Errorf("last_success_age_seconds = (%v, %v), want >= 0", v, ok)
	}
}

func extractGoVersion(samples []metricSample) string {
	for _, s := range samples {
		if s.name == "radosgw_exporter_build_info" {
			return s.labels["goversion"]
		}
	}
	return ""
}
