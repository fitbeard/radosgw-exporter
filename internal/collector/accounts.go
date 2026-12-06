package collector

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ceph/go-ceph/rgw/admin"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	// accountDiscoveryTTL controls how often account IDs are rediscovered from
	// the user list when running without the users collector.
	accountDiscoveryTTL = 10 * time.Minute
	// accountFetchConcurrency bounds in-flight per-account GetAccount calls.
	accountFetchConcurrency = 8
)

// AccountsCollector reports account (IAM) limits, quotas, and aggregated bucket
// storage. Account quota reads require Ceph v20.2.2+ / Umbrella; on older
// builds GetAccount still returns limits but the quota fields may be empty.
type AccountsCollector struct {
	client             RGWClient
	bucketCache        *BucketCache
	userCache          *UserCache
	alwaysUseUserCache bool
	extraIDs           []string
	logger             *slog.Logger

	mu            sync.Mutex
	discovered    map[string]struct{}
	hasDiscovered bool
	lastDiscovery time.Time

	total          *prometheus.Desc
	info           *prometheus.Desc
	sizeBytes      *prometheus.Desc
	sizeActual     *prometheus.Desc
	objects        *prometheus.Desc
	bucketCount    *prometheus.Desc
	maxUsers       *prometheus.Desc
	maxRoles       *prometheus.Desc
	maxGroups      *prometheus.Desc
	maxBuckets     *prometheus.Desc
	maxAccessKeys  *prometheus.Desc
	quotaEnabled   *prometheus.Desc
	quotaMaxSize   *prometheus.Desc
	quotaMaxObj    *prometheus.Desc
	bqQuotaEnabled *prometheus.Desc
	bqQuotaMaxSize *prometheus.Desc
	bqQuotaMaxObj  *prometheus.Desc
}

// NewAccountsCollector builds an AccountsCollector. When shareUsersPerCycle is
// true (i.e. the users collector is also enabled), account IDs are derived from
// the shared per-cycle UserCache with zero extra RGW requests; otherwise
// discovery is cached for accountDiscoveryTTL.
func NewAccountsCollector(client RGWClient, bucketCache *BucketCache, userCache *UserCache, shareUsersPerCycle bool, extraIDs []string, logger *slog.Logger) *AccountsCollector {
	if logger == nil {
		logger = slog.Default()
	}
	al := []string{"account", "name", "tenant"}
	return &AccountsCollector{
		client:             client,
		bucketCache:        bucketCache,
		userCache:          userCache,
		alwaysUseUserCache: shareUsersPerCycle,
		extraIDs:           extraIDs,
		logger:             logger,
		discovered:         make(map[string]struct{}),

		total:          newGauge("", "accounts_total", "Number of accounts scraped.", nil),
		info:           newGauge("account", "info", "Account metadata; constant 1 with identifying labels.", al),
		sizeBytes:      newGauge("account", "size_bytes", "Total logical size of buckets owned by the account in bytes (aggregated).", al),
		sizeActual:     newGauge("account", "size_actual_bytes", "Total actual (block-rounded) size of buckets owned by the account in bytes (aggregated).", al),
		objects:        newGauge("account", "objects", "Total number of objects in buckets owned by the account (aggregated).", al),
		bucketCount:    newGauge("account", "buckets", "Number of buckets owned directly by the account.", al),
		maxUsers:       newGauge("account", "max_users", "Maximum number of users the account may contain.", al),
		maxRoles:       newGauge("account", "max_roles", "Maximum number of roles the account may contain.", al),
		maxGroups:      newGauge("account", "max_groups", "Maximum number of groups the account may contain.", al),
		maxBuckets:     newGauge("account", "max_buckets", "Maximum number of buckets the account may contain.", al),
		maxAccessKeys:  newGauge("account", "max_access_keys", "Maximum number of access keys the account may contain.", al),
		quotaEnabled:   newGauge("account", "quota_enabled", "Whether the account quota is enabled (1) or not (0).", al),
		quotaMaxSize:   newGauge("account", "quota_max_size_bytes", "Account quota max size in bytes (-1 = unlimited).", al),
		quotaMaxObj:    newGauge("account", "quota_max_objects", "Account quota max object count (-1 = unlimited).", al),
		bqQuotaEnabled: newGauge("account", "bucket_quota_enabled", "Whether the account default per-bucket quota is enabled (1) or not (0).", al),
		bqQuotaMaxSize: newGauge("account", "bucket_quota_max_size_bytes", "Account default per-bucket quota max size in bytes (-1 = unlimited).", al),
		bqQuotaMaxObj:  newGauge("account", "bucket_quota_max_objects", "Account default per-bucket quota max object count (-1 = unlimited).", al),
	}
}

// Name implements Collector.
func (c *AccountsCollector) Name() string { return "accounts" }

// Scrape implements Collector.
func (c *AccountsCollector) Scrape(ctx context.Context, ch chan<- prometheus.Metric) error {
	ids, err := c.accountIDs(ctx)
	if err != nil {
		return err
	}

	// Aggregate bucket usage per owner. Propagate errors so the Exporter
	// stale-serves the previous snapshot instead of overwriting account
	// storage metrics with zeros.
	agg, err := c.aggregateByOwner(ctx)
	if err != nil {
		return err
	}

	sortedIDs := make([]string, 0, len(ids))
	for id := range ids {
		sortedIDs = append(sortedIDs, id)
	}
	sort.Strings(sortedIDs)

	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, accountFetchConcurrency)
		mu       sync.Mutex
		firstErr error
		scraped  atomic.Int64
	)

loop:
	for _, id := range sortedIDs {
		select {
		case <-ctx.Done():
			mu.Lock()
			if firstErr == nil {
				firstErr = ctx.Err()
			}
			mu.Unlock()
			break loop
		case sem <- struct{}{}:
		}

		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()

			acc, err := c.client.GetAccount(ctx, id)
			if err != nil {
				if isAccountNotFound(err) {
					c.logger.Warn("skipping missing account during scrape", "account_id", id, "err", err)
					return
				}
				c.logger.Warn("failed to fetch account", "account_id", id, "err", err)
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			c.emitAccount(ch, acc, agg[acc.ID])
			scraped.Add(1)
		}(id)
	}
	wg.Wait()

	if firstErr != nil {
		return firstErr
	}

	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, float64(scraped.Load()))
	return nil
}

// ownerUsage accumulates bucket usage for one owner.
type ownerUsage struct {
	size    float64
	actual  float64
	objects float64
	buckets float64
}

// aggregateByOwner sums bucket usage per owner from the shared snapshot.
func (c *AccountsCollector) aggregateByOwner(ctx context.Context) (map[string]ownerUsage, error) {
	buckets, err := c.bucketCache.Get(ctx)
	if err != nil {
		return nil, err
	}
	agg := make(map[string]ownerUsage)
	for i := range buckets {
		b := buckets[i]
		main := b.Usage.RgwMain
		u := agg[b.Owner]
		u.size += derefU64(main.Size)
		u.actual += derefU64(main.SizeActual)
		u.objects += derefU64(main.NumObjects)
		u.buckets++
		agg[b.Owner] = u
	}
	return agg, nil
}

func (c *AccountsCollector) emitAccount(ch chan<- prometheus.Metric, a admin.Account, u ownerUsage) {
	labels := []string{a.ID, a.Name, a.Tenant}

	ch <- prometheus.MustNewConstMetric(c.info, prometheus.GaugeValue, 1, labels...)
	ch <- prometheus.MustNewConstMetric(c.sizeBytes, prometheus.GaugeValue, u.size, labels...)
	ch <- prometheus.MustNewConstMetric(c.sizeActual, prometheus.GaugeValue, u.actual, labels...)
	ch <- prometheus.MustNewConstMetric(c.objects, prometheus.GaugeValue, u.objects, labels...)
	ch <- prometheus.MustNewConstMetric(c.bucketCount, prometheus.GaugeValue, u.buckets, labels...)
	ch <- prometheus.MustNewConstMetric(c.maxUsers, prometheus.GaugeValue, derefI64(a.MaxUsers), labels...)
	ch <- prometheus.MustNewConstMetric(c.maxRoles, prometheus.GaugeValue, derefI64(a.MaxRoles), labels...)
	ch <- prometheus.MustNewConstMetric(c.maxGroups, prometheus.GaugeValue, derefI64(a.MaxGroups), labels...)
	ch <- prometheus.MustNewConstMetric(c.maxBuckets, prometheus.GaugeValue, derefI64(a.MaxBuckets), labels...)
	ch <- prometheus.MustNewConstMetric(c.maxAccessKeys, prometheus.GaugeValue, derefI64(a.MaxAccessKeys), labels...)

	emitQuota(ch, a.Quota, labels, c.quotaEnabled, c.quotaMaxSize, c.quotaMaxObj)
	emitQuota(ch, a.BucketQuota, labels, c.bqQuotaEnabled, c.bqQuotaMaxSize, c.bqQuotaMaxObj)
}

// accountIDs returns the union of configured extra IDs and IDs discovered from
// the shared UserCache. When running without the users collector, discovery
// results are cached for accountDiscoveryTTL (even when zero accounts exist).
func (c *AccountsCollector) accountIDs(ctx context.Context) (map[string]struct{}, error) {
	c.mu.Lock()
	needDiscovery := c.alwaysUseUserCache || !c.hasDiscovered || time.Since(c.lastDiscovery) > accountDiscoveryTTL
	hasPrev := c.hasDiscovered
	c.mu.Unlock()

	if needDiscovery {
		if err := c.discover(ctx); err != nil {
			// Fall back to previously discovered or explicitly configured IDs
			// if available; otherwise surface the error.
			if !hasPrev && len(c.extraIDs) == 0 {
				return nil, err
			}
			c.logger.Warn("account discovery failed; using cached/extra account IDs", "err", err)
		}
	}

	ids := make(map[string]struct{})
	c.mu.Lock()
	for id := range c.discovered {
		ids[id] = struct{}{}
	}
	c.mu.Unlock()
	for _, id := range c.extraIDs {
		ids[id] = struct{}{}
	}
	return ids, nil
}

// discover reads users from the shared UserCache and records distinct non-empty AccountIDs.
func (c *AccountsCollector) discover(ctx context.Context) error {
	users, err := c.userCache.Get(ctx)
	if err != nil {
		return err
	}

	found := make(map[string]struct{})
	for i := range users {
		if aid := users[i].User.AccountID; aid != "" {
			found[aid] = struct{}{}
		}
	}

	c.mu.Lock()
	c.discovered = found
	c.hasDiscovered = true
	c.lastDiscovery = time.Now()
	c.mu.Unlock()
	return nil
}

func isAccountNotFound(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, admin.ErrNoSuchUser) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "NoSuchEntity") || strings.Contains(msg, "NoSuchAccount")
}
