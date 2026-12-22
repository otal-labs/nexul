// Package ratelimit holds a token bucket for each key.
package ratelimit

import (
	"sync"

	"golang.org/x/time/rate"
)

// Keyed gives each key a bucket of its own, so one busy key never spends another's.
// shortcut: in memory in one process, so a restart forgets the counts; move them to SQLite if Nexul ever runs more than one server.
type Keyed struct {
	perSecond rate.Limit
	burst     int
	maxKeys   int
	mu        sync.Mutex
	buckets   map[string]*rate.Limiter
}

// NewKeyed lets each key perSecond events a second with a burst of burst. Past maxKeys keys it starts over, which forgets
// only who was recently busy; 0 remembers every key, for keys the instance itself makes, such as its projects.
func NewKeyed(perSecond rate.Limit, burst, maxKeys int) *Keyed {
	return &Keyed{perSecond: perSecond, burst: burst, maxKeys: maxKeys, buckets: map[string]*rate.Limiter{}}
}

// Of is key's bucket.
func (k *Keyed) Of(key string) *rate.Limiter {
	k.mu.Lock()
	defer k.mu.Unlock()
	if b, ok := k.buckets[key]; ok {
		return b
	}
	if k.maxKeys > 0 && len(k.buckets) >= k.maxKeys {
		k.buckets = map[string]*rate.Limiter{}
	}
	b := rate.NewLimiter(k.perSecond, k.burst)
	k.buckets[key] = b
	return b
}
