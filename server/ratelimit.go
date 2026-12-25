package main

import (
	"strings"
	"sync"
	"time"
)

type bucket struct {
	hits []int64
}

// RateLimiter is a small in-memory sliding-window limiter.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	lastGC  int64
}

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{buckets: map[string]*bucket{}}
}

// Allow returns whether the request is allowed and, when denied, retry-after seconds.
func (rl *RateLimiter) Allow(key string, limit int, window time.Duration) (bool, int) {
	if limit <= 0 {
		return true, 0
	}
	now := time.Now().UnixNano()
	win := window.Nanoseconds()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if now-rl.lastGC > int64(60*time.Second) || len(rl.buckets) > 4000 {
		rl.gc(now, win)
	}
	b := rl.buckets[key]
	if b == nil {
		b = &bucket{}
		rl.buckets[key] = b
	}
	cut := now - win
	idx := 0
	for idx < len(b.hits) && b.hits[idx] <= cut {
		idx++
	}
	if idx > 0 {
		b.hits = append(b.hits[:0], b.hits[idx:]...)
	}
	if len(b.hits) >= limit {
		wait := int((b.hits[0] + win - now) / int64(time.Second))
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	b.hits = append(b.hits, now)
	return true, 0
}

func (rl *RateLimiter) gc(now, win int64) {
	rl.lastGC = now
	cut := now - win
	for k, b := range rl.buckets {
		if len(b.hits) == 0 || b.hits[len(b.hits)-1] <= cut {
			delete(rl.buckets, k)
		}
	}
}

// LoginGuard tracks failed admin logins per IP and per username with
// escalating lockouts (5 failures in 5 min -> 5 min, then 10 min / 30 min / 2 h
// as failures accumulate within 24 hours).
type LoginGuard struct {
	mu           sync.Mutex
	failures     map[string][]int64
	blockedUntil map[string]int64
}

func NewLoginGuard() *LoginGuard {
	return &LoginGuard{failures: map[string][]int64{}, blockedUntil: map[string]int64{}}
}

const (
	loginFailLimit  = 5
	loginFailWindow = 300  // seconds
	loginHistory    = 86400 // seconds
)

func pruneTS(list []int64, cut int64) []int64 {
	idx := 0
	for idx < len(list) && list[idx] <= cut {
		idx++
	}
	if idx == 0 {
		return list
	}
	return append([]int64(nil), list[idx:]...)
}

func countSince(list []int64, cut int64) int {
	n := 0
	for _, ts := range list {
		if ts > cut {
			n++
		}
	}
	return n
}

func loginKeys(ip, username string) []string {
	keys := []string{"ip:" + ip}
	if username != "" {
		keys = append(keys, "user:"+strings.ToLower(username))
	}
	return keys
}

func (g *LoginGuard) Blocked(ip, username string) (bool, int) {
	now := nowUnix()
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, key := range loginKeys(ip, username) {
		if until := g.blockedUntil[key]; until > now {
			retry := int(until - now)
			if retry < 1 {
				retry = 1
			}
			return true, retry
		}
	}
	return false, 0
}

// Fail records a failed login and reports whether a lock was just triggered,
// the lock duration (seconds) and the number of failures in the recent window.
func (g *LoginGuard) Fail(ip, username string) (bool, int, int) {
	now := nowUnix()
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.failures) > 4000 {
		cut := now - loginHistory
		for k, list := range g.failures {
			if len(list) == 0 || list[len(list)-1] <= cut {
				delete(g.failures, k)
				delete(g.blockedUntil, k)
			}
		}
	}
	triggered := false
	maxLock := 0
	maxRecent := 0
	for _, key := range loginKeys(ip, username) {
		list := pruneTS(g.failures[key], now-loginHistory)
		list = append(list, now)
		g.failures[key] = list
		recent := countSince(list, now-loginFailWindow)
		if recent >= loginFailLimit {
			lock := int64(loginFailWindow)
			switch {
			case len(list) >= 30:
				lock = 7200
			case len(list) >= 15:
				lock = 1800
			case len(list) >= 10:
				lock = 600
			}
			if until := now + lock; until > g.blockedUntil[key] {
				g.blockedUntil[key] = until
				triggered = true
			}
			if int(lock) > maxLock {
				maxLock = int(lock)
			}
			if recent > maxRecent {
				maxRecent = recent
			}
		}
	}
	return triggered, maxLock, maxRecent
}

func (g *LoginGuard) Reset(ip, username string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, key := range loginKeys(ip, username) {
		delete(g.failures, key)
		delete(g.blockedUntil, key)
	}
}
