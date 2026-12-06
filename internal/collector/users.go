package collector

import (
	"context"

	"github.com/ceph/go-ceph/rgw/admin"
	"github.com/prometheus/client_golang/prometheus"
)

// UsersCollector reports per-user stored capacity and quota for standalone
// (non-account) users only. Users that belong to an account are represented by
// the accounts collector: account members don't own buckets (the account does)
// and quota is enforced at the account level, so exporting them here would
// double-count storage and expose unenforced default quotas.
type UsersCollector struct {
	cache *UserCache

	total          *prometheus.Desc
	sizeBytes      *prometheus.Desc
	objects        *prometheus.Desc
	maxBuckets     *prometheus.Desc
	suspended      *prometheus.Desc
	quotaEnabled   *prometheus.Desc
	quotaMaxSize   *prometheus.Desc
	quotaMaxObj    *prometheus.Desc
	bqQuotaEnabled *prometheus.Desc
	bqQuotaMaxSize *prometheus.Desc
	bqQuotaMaxObj  *prometheus.Desc
}

// NewUsersCollector builds a UsersCollector backed by a shared UserCache.
func NewUsersCollector(cache *UserCache) *UsersCollector {
	ul := []string{"user"}
	return &UsersCollector{
		cache:          cache,
		total:          newGauge("", "users_total", "Number of standalone (non-account) RGW users.", nil),
		sizeBytes:      newGauge("user", "size_bytes", "Total stored size for the user in bytes.", ul),
		objects:        newGauge("user", "objects", "Total number of objects owned by the user.", ul),
		maxBuckets:     newGauge("user", "max_buckets", "Maximum number of buckets the user may create.", ul),
		suspended:      newGauge("user", "suspended", "Whether the user is suspended (1) or not (0).", ul),
		quotaEnabled:   newGauge("user", "quota_enabled", "Whether the user quota is enabled (1) or not (0).", ul),
		quotaMaxSize:   newGauge("user", "quota_max_size_bytes", "User quota max size in bytes (-1 = unlimited).", ul),
		quotaMaxObj:    newGauge("user", "quota_max_objects", "User quota max object count (-1 = unlimited).", ul),
		bqQuotaEnabled: newGauge("user", "bucket_quota_enabled", "Whether the user's default per-bucket quota is enabled (1) or not (0).", ul),
		bqQuotaMaxSize: newGauge("user", "bucket_quota_max_size_bytes", "User default per-bucket quota max size in bytes (-1 = unlimited).", ul),
		bqQuotaMaxObj:  newGauge("user", "bucket_quota_max_objects", "User default per-bucket quota max object count (-1 = unlimited).", ul),
	}
}

// Name implements Collector.
func (c *UsersCollector) Name() string { return "users" }

// Scrape implements Collector.
func (c *UsersCollector) Scrape(ctx context.Context, ch chan<- prometheus.Metric) error {
	users, err := c.cache.Get(ctx)
	if err != nil {
		return err
	}

	var standalone float64
	for i := range users {
		entry := users[i]
		// Skip account members entirely; they belong to the accounts collector.
		if entry.User.AccountID != "" {
			continue
		}
		standalone++
		// Label by the uid we requested (the canonical form from the user
		// listing, e.g. "$oidc$<id>" or "tenant$user"), not u.ID: go-ceph
		// strips the tenant prefix from the returned ID, which would break
		// joins against bucket "owner" (which keeps the full form).
		c.emitUser(ch, entry.UID, entry.User)
	}

	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, standalone)
	return nil
}

func (c *UsersCollector) emitUser(ch chan<- prometheus.Metric, uid string, u admin.User) {
	labels := []string{uid}

	ch <- prometheus.MustNewConstMetric(c.sizeBytes, prometheus.GaugeValue, derefU64(u.Stat.Size), labels...)
	ch <- prometheus.MustNewConstMetric(c.objects, prometheus.GaugeValue, derefU64(u.Stat.NumObjects), labels...)
	ch <- prometheus.MustNewConstMetric(c.maxBuckets, prometheus.GaugeValue, derefInt(u.MaxBuckets), labels...)

	suspended := 0.0
	if u.Suspended != nil && *u.Suspended != 0 {
		suspended = 1.0
	}
	ch <- prometheus.MustNewConstMetric(c.suspended, prometheus.GaugeValue, suspended, labels...)

	emitQuota(ch, u.UserQuota, labels, c.quotaEnabled, c.quotaMaxSize, c.quotaMaxObj)
	emitQuota(ch, u.BucketQuota, labels, c.bqQuotaEnabled, c.bqQuotaMaxSize, c.bqQuotaMaxObj)
}

// emitQuota is shared by the users and accounts collectors.
func emitQuota(ch chan<- prometheus.Metric, q admin.QuotaSpec, labels []string, enabled, maxSize, maxObj *prometheus.Desc) {
	ch <- prometheus.MustNewConstMetric(enabled, prometheus.GaugeValue, boolToFloat(q.Enabled), labels...)
	if q.MaxSize != nil {
		ch <- prometheus.MustNewConstMetric(maxSize, prometheus.GaugeValue, derefQuotaLimit(q.MaxSize), labels...)
	}
	if q.MaxObjects != nil {
		ch <- prometheus.MustNewConstMetric(maxObj, prometheus.GaugeValue, derefQuotaLimit(q.MaxObjects), labels...)
	}
}
