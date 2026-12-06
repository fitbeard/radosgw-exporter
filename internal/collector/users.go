package collector

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/ceph/go-ceph/rgw/admin"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/fitbeard/radosgw-exporter/internal/rgw"
)

// userFetchConcurrency bounds the number of in-flight per-user GetUser calls.
const userFetchConcurrency = 8

// UsersCollector reports per-user stored capacity and quota for standalone
// (non-account) users only. Users that belong to an account are represented by
// the accounts collector: account members don't own buckets (the account does)
// and quota is enforced at the account level, so exporting them here would
// double-count storage and expose unenforced default quotas. User listing is a
// single call; per-user stats require one GetUser call each (fanned out with
// bounded concurrency).
type UsersCollector struct {
	client *rgw.Client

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

// NewUsersCollector builds a UsersCollector.
func NewUsersCollector(client *rgw.Client) *UsersCollector {
	ul := []string{"user"}
	return &UsersCollector{
		client:         client,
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
	uids, err := c.client.GetUsers(ctx)
	if err != nil {
		return err
	}
	if uids == nil {
		return nil
	}

	var (
		wg         sync.WaitGroup
		sem        = make(chan struct{}, userFetchConcurrency)
		mu         sync.Mutex
		firstErr   error
		standalone atomic.Int64
	)

	withStats := true
	for _, uid := range *uids {
		wg.Add(1)
		sem <- struct{}{}
		go func(uid string) {
			defer wg.Done()
			defer func() { <-sem }()

			u, err := c.client.GetUser(ctx, admin.User{ID: uid, GenerateStat: &withStats})
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			// Skip account members entirely; they belong to the accounts
			// collector (see type doc).
			if u.AccountID != "" {
				return
			}
			standalone.Add(1)
			// Label by the uid we requested (the canonical form from the user
			// listing, e.g. "$oidc$<id>" or "tenant$user"), not u.ID: go-ceph
			// strips the tenant prefix from the returned ID, which would break
			// joins against bucket "owner" (which keeps the full form).
			c.emitUser(ch, uid, u)
		}(uid)
	}
	wg.Wait()

	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, float64(standalone.Load()))
	return firstErr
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
		ch <- prometheus.MustNewConstMetric(maxSize, prometheus.GaugeValue, derefI64(q.MaxSize), labels...)
	}
	if q.MaxObjects != nil {
		ch <- prometheus.MustNewConstMetric(maxObj, prometheus.GaugeValue, derefI64(q.MaxObjects), labels...)
	}
}
