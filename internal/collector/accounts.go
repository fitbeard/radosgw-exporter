package collector

import (
	"context"
	"sync"
	"time"

	"github.com/ceph/go-ceph/rgw/admin"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/fitbeard/radosgw-exporter/internal/rgw"
)

// accountDiscoveryTTL controls how often account IDs are rediscovered from the
// user list. Accounts change rarely, and the Admin Ops API has no "list
// accounts" endpoint, so we derive IDs from users and cache them.
const accountDiscoveryTTL = 10 * time.Minute

// AccountsCollector reports account (IAM) limits and quotas. Account quota
// reads require Ceph v20.2.2+ / Umbrella; on older builds GetAccount still
// returns limits but the quota fields may be empty.
type AccountsCollector struct {
	client   *rgw.Client
	cache    *BucketCache
	extraIDs []string

	mu            sync.Mutex
	discovered    map[string]struct{}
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

// NewAccountsCollector builds an AccountsCollector. extraIDs are always scraped
// in addition to IDs discovered from users.
func NewAccountsCollector(client *rgw.Client, cache *BucketCache, extraIDs []string) *AccountsCollector {
	al := []string{"account", "name", "tenant"}
	return &AccountsCollector{
		client:     client,
		cache:      cache,
		extraIDs:   extraIDs,
		discovered: make(map[string]struct{}),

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

	// Aggregate bucket usage per owner. Account-owned buckets carry the account
	// ID in their Owner field, so this gives per-account storage totals. Member
	// user-owned buckets are not included. Degrades gracefully if the shared
	// bucket snapshot is unavailable.
	agg := c.aggregateByOwner(ctx)

	var scraped float64
	for id := range ids {
		acc, err := c.client.GetAccount(ctx, id)
		if err != nil {
			// A single missing/forbidden account should not fail the whole
			// collector; skip it and keep going.
			continue
		}
		c.emitAccount(ch, acc, agg[acc.ID])
		scraped++
	}
	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, scraped)
	return nil
}

// ownerUsage accumulates bucket usage for one owner.
type ownerUsage struct {
	size    float64
	actual  float64
	objects float64
	buckets float64
}

// aggregateByOwner sums bucket usage per owner from the shared snapshot. Returns
// an empty map (not nil) if the snapshot cannot be fetched.
func (c *AccountsCollector) aggregateByOwner(ctx context.Context) map[string]ownerUsage {
	agg := make(map[string]ownerUsage)
	buckets, err := c.cache.Get(ctx)
	if err != nil {
		return agg
	}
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
	return agg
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
// the user list. Discovery results are cached for accountDiscoveryTTL.
func (c *AccountsCollector) accountIDs(ctx context.Context) (map[string]struct{}, error) {
	c.mu.Lock()
	needDiscovery := time.Since(c.lastDiscovery) > accountDiscoveryTTL || len(c.discovered) == 0
	c.mu.Unlock()

	if needDiscovery {
		if err := c.discover(ctx); err != nil {
			// Fall through: we can still scrape configured extra IDs even if
			// discovery failed.
			if len(c.extraIDs) == 0 {
				return nil, err
			}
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

// discover scans users and records the distinct non-empty AccountIDs.
func (c *AccountsCollector) discover(ctx context.Context) error {
	uids, err := c.client.GetUsers(ctx)
	if err != nil {
		return err
	}
	if uids == nil {
		return nil
	}

	var (
		wg      sync.WaitGroup
		sem     = make(chan struct{}, userFetchConcurrency)
		mu      sync.Mutex
		found   = make(map[string]struct{})
		withNil *bool
	)
	for _, uid := range *uids {
		wg.Add(1)
		sem <- struct{}{}
		go func(uid string) {
			defer wg.Done()
			defer func() { <-sem }()
			u, err := c.client.GetUser(ctx, admin.User{ID: uid, GenerateStat: withNil})
			if err != nil || u.AccountID == "" {
				return
			}
			mu.Lock()
			found[u.AccountID] = struct{}{}
			mu.Unlock()
		}(uid)
	}
	wg.Wait()

	c.mu.Lock()
	c.discovered = found
	c.lastDiscovery = time.Now()
	c.mu.Unlock()
	return nil
}
