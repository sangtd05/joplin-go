package api

import (
	"strings"
	"sync"
)

const (
	loginMaxEmailFailures = 10
	loginMaxIPFailures    = 100
	loginWindowMs         = 5 * 60 * 1000
)

type limitEntry struct {
	failures int
	first    int64
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: map[string]*limitEntry{}}
}

func (l *loginLimiter) allow(ip, email string) bool {
	now := apiNowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 10000 {
		for k, e := range l.entries {
			if now-e.first > loginWindowMs {
				delete(l.entries, k)
			}
		}
	}
	if e := l.entries["e:"+strings.ToLower(strings.TrimSpace(email))]; e != nil && now-e.first <= loginWindowMs && e.failures >= loginMaxEmailFailures {
		return false
	}
	if e := l.entries["ip:"+ip]; e != nil && now-e.first <= loginWindowMs && e.failures >= loginMaxIPFailures {
		return false
	}
	return true
}

func (l *loginLimiter) fail(ip, email string) {
	now := apiNowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	add := func(key string) {
		e := l.entries[key]
		if e == nil || now-e.first > loginWindowMs {
			l.entries[key] = &limitEntry{failures: 1, first: now}
			return
		}
		e.failures++
	}
	add("e:" + strings.ToLower(strings.TrimSpace(email)))
	if ip != "" {
		add("ip:" + ip)
	}
}

func (l *loginLimiter) reset(email string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, "e:"+strings.ToLower(strings.TrimSpace(email)))
}
