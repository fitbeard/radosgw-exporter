package collector

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
)

// BucketsCollector reports per-bucket storage usage and quota, sourced from the
// Admin Ops API bucket stats (GET /{admin}/bucket?stats). Per-bucket series are
// gated by size/object thresholds to control cardinality on large clusters.
type BucketsCollector struct {
	cache     *BucketCache
	minSize   uint64
	minObject uint64

	total        *prometheus.Desc
	emitted      *prometheus.Desc
	sizeBytes    *prometheus.Desc
	sizeActual   *prometheus.Desc
	objects      *prometheus.Desc
	shards       *prometheus.Desc
	quotaEnabled *prometheus.Desc
	quotaMaxSize *prometheus.Desc
	quotaMaxObj  *prometheus.Desc
}

// NewBucketsCollector builds a BucketsCollector.
func NewBucketsCollector(cache *BucketCache, minSize, minObjects uint64) *BucketsCollector {
	bl := []string{"bucket", "owner"}
	return &BucketsCollector{
		cache:     cache,
		minSize:   minSize,
		minObject: minObjects,

		total:        newGauge("", "buckets_total", "Total number of buckets known to RGW.", nil),
		emitted:      newGauge("", "buckets_emitted", "Number of buckets emitted as per-bucket series after threshold filtering.", nil),
		sizeBytes:    newGauge("bucket", "size_bytes", "Logical size of the bucket's rgw.main category in bytes.", bl),
		sizeActual:   newGauge("bucket", "size_actual_bytes", "Actual (rounded to block size) size of the bucket in bytes.", bl),
		objects:      newGauge("bucket", "objects", "Number of objects stored in the bucket (rgw.main).", bl),
		shards:       newGauge("bucket", "shards", "Number of bucket index shards.", bl),
		quotaEnabled: newGauge("bucket", "quota_enabled", "Whether an individual bucket quota is enabled (1) or not (0).", bl),
		quotaMaxSize: newGauge("bucket", "quota_max_size_bytes", "Bucket quota max size in bytes (-1 = unlimited).", bl),
		quotaMaxObj:  newGauge("bucket", "quota_max_objects", "Bucket quota max object count (-1 = unlimited).", bl),
	}
}

// Name implements Collector.
func (c *BucketsCollector) Name() string { return "buckets" }

// Scrape implements Collector.
func (c *BucketsCollector) Scrape(ctx context.Context, ch chan<- prometheus.Metric) error {
	buckets, err := c.cache.Get(ctx)
	if err != nil {
		return err
	}

	var emitted float64
	for i := range buckets {
		b := buckets[i]
		main := b.Usage.RgwMain

		size := derefU64(main.Size)
		objects := derefU64(main.NumObjects)

		// Cardinality gate: both thresholds must be met.
		if size < float64(c.minSize) || objects < float64(c.minObject) {
			continue
		}
		emitted++

		labels := []string{b.Bucket, b.Owner}
		ch <- prometheus.MustNewConstMetric(c.sizeBytes, prometheus.GaugeValue, size, labels...)
		ch <- prometheus.MustNewConstMetric(c.sizeActual, prometheus.GaugeValue, derefU64(main.SizeActual), labels...)
		ch <- prometheus.MustNewConstMetric(c.objects, prometheus.GaugeValue, objects, labels...)
		ch <- prometheus.MustNewConstMetric(c.shards, prometheus.GaugeValue, derefU64(b.NumShards), labels...)

		q := b.BucketQuota
		ch <- prometheus.MustNewConstMetric(c.quotaEnabled, prometheus.GaugeValue, boolToFloat(q.Enabled), labels...)
		if q.MaxSize != nil {
			ch <- prometheus.MustNewConstMetric(c.quotaMaxSize, prometheus.GaugeValue, derefQuotaLimit(q.MaxSize), labels...)
		}
		if q.MaxObjects != nil {
			ch <- prometheus.MustNewConstMetric(c.quotaMaxObj, prometheus.GaugeValue, derefQuotaLimit(q.MaxObjects), labels...)
		}
	}

	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, float64(len(buckets)))
	ch <- prometheus.MustNewConstMetric(c.emitted, prometheus.GaugeValue, emitted)
	return nil
}
