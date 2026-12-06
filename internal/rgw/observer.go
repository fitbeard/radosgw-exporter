package rgw

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Observer records lightweight per-operation telemetry for admin requests:
// last duration, error counts by reason, SlowDown counts, and last success
// time. The Client updates it; the exporter reads a Snapshot for emission.
type Observer struct {
	mu          sync.Mutex
	lastDur     map[string]float64
	errors      map[ObsErrKey]uint64
	slowdown    map[string]uint64
	lastSuccess map[string]float64
}

// ObsErrKey identifies an error bucket by operation and reason.
type ObsErrKey struct {
	Op     string
	Reason string
}

// ObsSnapshot is an immutable copy of the Observer's counters.
type ObsSnapshot struct {
	Duration    map[string]float64
	Errors      map[ObsErrKey]uint64
	Slowdown    map[string]uint64
	LastSuccess map[string]float64
}

func newObserver() *Observer {
	return &Observer{
		lastDur:     make(map[string]float64),
		errors:      make(map[ObsErrKey]uint64),
		slowdown:    make(map[string]uint64),
		lastSuccess: make(map[string]float64),
	}
}

func (o *Observer) observe(op string, d time.Duration, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lastDur[op] = d.Seconds()
	if err == nil {
		o.lastSuccess[op] = float64(time.Now().Unix())
		return
	}
	reason := classifyReason(err)
	o.errors[ObsErrKey{Op: op, Reason: reason}]++
	if reason == "slowdown" {
		o.slowdown[op]++
	}
}

// Snapshot returns an immutable copy of the current counters.
func (o *Observer) Snapshot() ObsSnapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	s := ObsSnapshot{
		Duration:    make(map[string]float64, len(o.lastDur)),
		Errors:      make(map[ObsErrKey]uint64, len(o.errors)),
		Slowdown:    make(map[string]uint64, len(o.slowdown)),
		LastSuccess: make(map[string]float64, len(o.lastSuccess)),
	}
	for k, v := range o.lastDur {
		s.Duration[k] = v
	}
	for k, v := range o.errors {
		s.Errors[k] = v
	}
	for k, v := range o.slowdown {
		s.Slowdown[k] = v
	}
	for k, v := range o.lastSuccess {
		s.LastSuccess[k] = v
	}
	return s
}

func classifyReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case isSlowDown(err):
		return "slowdown"
	default:
		return "other"
	}
}

// isSlowDown reports whether err is an RGW SlowDown (503) rate-limit response.
func isSlowDown(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SlowDown")
}
