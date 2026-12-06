package collector

import (
	"context"
	"sync"

	"github.com/ceph/go-ceph/rgw/admin"

	"github.com/fitbeard/radosgw-exporter/internal/rgw"
)

// BucketCache fetches the (heavy) bucket-with-stats listing at most once per
// collection cycle and shares it between the buckets and accounts collectors.
// The Exporter calls Reset at the start of each cycle; the first Get then
// fetches and subsequent Gets (including the concurrent one from another
// collector) reuse the result. The mutex is held across the fetch so concurrent
// callers serialize onto a single request rather than racing two.
type BucketCache struct {
	client *rgw.Client

	mu     sync.Mutex
	loaded bool
	data   []admin.Bucket
	err    error
}

// NewBucketCache builds a BucketCache.
func NewBucketCache(client *rgw.Client) *BucketCache {
	return &BucketCache{client: client}
}

// Reset clears the cached snapshot so the next Get refetches. Called once per
// collection cycle by the Exporter.
func (c *BucketCache) Reset() {
	c.mu.Lock()
	c.loaded = false
	c.data = nil
	c.err = nil
	c.mu.Unlock()
}

// Get returns the bucket-with-stats listing, fetching it once per cycle.
func (c *BucketCache) Get(ctx context.Context) ([]admin.Bucket, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		c.data, c.err = c.client.ListBucketsWithStat(ctx)
		c.loaded = true
	}
	return c.data, c.err
}
