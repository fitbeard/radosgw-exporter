package collector

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/ceph/go-ceph/rgw/admin"
)

// userFetchConcurrency bounds the number of in-flight per-user GetUser calls.
const userFetchConcurrency = 8

// FetchedUser pairs the canonical UID returned by GetUsers (which preserves any
// tenant or OIDC prefix such as "$oidc$<id>" or "tenant$user") with the User
// payload returned by GetUser.
type FetchedUser struct {
	UID  string
	User admin.User
}

// UserCache fetches all RGW users at most once per collection cycle so the
// users and accounts collectors never duplicate GetUsers / GetUser calls.
type UserCache struct {
	client    RGWClient
	withStats bool
	logger    *slog.Logger

	mu     sync.Mutex
	loaded bool
	data   []FetchedUser
	err    error
}

// NewUserCache builds a UserCache. Set withStats=true when the users collector
// is enabled; set withStats=false when only accounts discovery needs user info.
func NewUserCache(client RGWClient, withStats bool, logger *slog.Logger) *UserCache {
	if logger == nil {
		logger = slog.Default()
	}
	return &UserCache{
		client:    client,
		withStats: withStats,
		logger:    logger,
	}
}

// Reset clears the cached snapshot so the next Get refetches. Called once per
// collection cycle by the Exporter.
func (c *UserCache) Reset() {
	c.mu.Lock()
	c.loaded = false
	c.data = nil
	c.err = nil
	c.mu.Unlock()
}

// Get returns all fetched users for the current cycle, fetching them once.
func (c *UserCache) Get(ctx context.Context) ([]FetchedUser, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		c.data, c.err = c.fetch(ctx)
		c.loaded = true
	}
	return c.data, c.err
}

func (c *UserCache) fetch(ctx context.Context) ([]FetchedUser, error) {
	uids, err := c.client.GetUsers(ctx)
	if err != nil {
		return nil, err
	}
	if uids == nil || len(*uids) == 0 {
		return nil, nil
	}

	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, userFetchConcurrency)
		mu       sync.Mutex
		users    = make([]FetchedUser, 0, len(*uids))
		firstErr error
	)

	var genStat *bool
	if c.withStats {
		t := true
		genStat = &t
	}

loop:
	for _, uid := range *uids {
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
		go func(uid string) {
			defer wg.Done()
			defer func() { <-sem }()

			u, err := c.client.GetUser(ctx, admin.User{ID: uid, GenerateStat: genStat})
			if err != nil {
				// A user deleted between GetUsers and GetUser should not fail
				// the entire scrape cycle.
				if errors.Is(err, admin.ErrNoSuchUser) {
					c.logger.Debug("skipping vanished user during scrape", "uid", uid)
					return
				}
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			mu.Lock()
			users = append(users, FetchedUser{UID: uid, User: u})
			mu.Unlock()
		}(uid)
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}
	return users, nil
}
