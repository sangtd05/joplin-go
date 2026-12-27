package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"joplin-go/internal/apperr"
	"math"
	"strings"
	"sync"
)

const (
	limitUnitSeconds = "seconds"
	limitUnitMinutes = "minutes"
)

type limitBucket struct {
	count int
	first int64
}

type windowLimiter struct {
	mu       sync.Mutex
	limit    int
	windowMs int64
	entries  map[string]*limitBucket
}

func newWindowLimiter(limit int, windowMs int64) *windowLimiter {
	return &windowLimiter{limit: limit, windowMs: windowMs, entries: map[string]*limitBucket{}}
}

func (l *windowLimiter) tooMany(b *limitBucket, now int64, message, unit string) error {
	remaining := l.windowMs - (now - b.first)
	if remaining < 1 {
		remaining = 1
	}
	if unit == limitUnitMinutes {
		mins := int(math.Ceil(float64(remaining) / 60000))
		return apperr.New(429, fmt.Sprintf("%s. Please try again in %d minutes.", message, mins))
	}
	secs := int(math.Ceil(float64(remaining) / 1000))
	return apperr.New(429, fmt.Sprintf("%s. Please try again in %d seconds.", message, secs))
}

func (l *windowLimiter) pruneLocked(now int64) {
	if len(l.entries) <= 10000 {
		return
	}
	for k, b := range l.entries {
		if now-b.first > l.windowMs {
			delete(l.entries, k)
		}
	}
}

func (l *windowLimiter) consume(key, message, unit string) error {
	now := apiNowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	b := l.entries[key]
	if b == nil || now-b.first > l.windowMs {
		l.entries[key] = &limitBucket{count: 1, first: now}
		return nil
	}
	if b.count >= l.limit {
		return l.tooMany(b, now, message, unit)
	}
	b.count++
	return nil
}

func (l *windowLimiter) check(key, message, unit string) error {
	now := apiNowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.entries[key]
	if b != nil && now-b.first <= l.windowMs && b.count >= l.limit {
		return l.tooMany(b, now, message, unit)
	}
	return nil
}

type accountFailureEntry struct {
	failures int
	first    int64
	seen     map[string]bool
}

type accountFailureLimiter struct {
	mu       sync.Mutex
	limit    int
	windowMs int64
	message  string
	entries  map[string]*accountFailureEntry
	keyLocks map[string]*sync.Mutex
}

func newAccountFailureLimiter(limit int, windowMs int64, message string) *accountFailureLimiter {
	return &accountFailureLimiter{
		limit:    limit,
		windowMs: windowMs,
		message:  message,
		entries:  map[string]*accountFailureEntry{},
		keyLocks: map[string]*sync.Mutex{},
	}
}

func normaliseAccountKey(key string) string {
	return strings.ToLower(strings.TrimSpace(key))
}

func (l *accountFailureLimiter) lockForKey(key string) *sync.Mutex {
	l.mu.Lock()
	defer l.mu.Unlock()
	m := l.keyLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		l.keyLocks[key] = m
	}
	return m
}

func (l *accountFailureLimiter) activeEntry(key string, now int64) *accountFailureEntry {
	e := l.entries[key]
	if e != nil && now-e.first > l.windowMs {
		delete(l.entries, key)
		return nil
	}
	return e
}

func (l *accountFailureLimiter) blockedError(e *accountFailureEntry, now int64) error {
	remaining := l.windowMs - (now - e.first)
	if remaining < 1 {
		remaining = 1
	}
	secs := int(math.Ceil(float64(remaining) / 1000))
	return apperr.New(429, fmt.Sprintf("%s. Please try again in %d seconds.", l.message, secs))
}

func (l *accountFailureLimiter) run(key, attemptKey string, attempt func() error) error {
	key = normaliseAccountKey(key)
	keyLock := l.lockForKey(key)
	keyLock.Lock()
	defer keyLock.Unlock()

	now := apiNowMs()
	l.mu.Lock()
	e := l.activeEntry(key, now)
	if e != nil && e.failures >= l.limit {
		err := l.blockedError(e, now)
		l.mu.Unlock()
		return err
	}
	l.mu.Unlock()

	err := attempt()
	if err == nil {
		l.mu.Lock()
		delete(l.entries, key)
		l.mu.Unlock()
		return nil
	}
	if apperr.HTTPCode(err) != 403 {
		return err
	}

	now = apiNowMs()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) > 10000 {
		for k, entry := range l.entries {
			if now-entry.first > l.windowMs {
				delete(l.entries, k)
			}
		}
	}
	e = l.activeEntry(key, now)
	if e == nil {
		e = &accountFailureEntry{first: now, seen: map[string]bool{}}
		l.entries[key] = e
	}
	sum := sha256.Sum256([]byte(key + "\n" + attemptKey))
	h := hex.EncodeToString(sum[:])
	if !e.seen[h] {
		e.seen[h] = true
		e.failures++
	}
	return err
}

type rateLimiters struct {
	loginIP           *windowLimiter
	loginAccount      *accountFailureLimiter
	loginCodeIP       *windowLimiter
	loginCodeFailures *windowLimiter
	shareInvites      *windowLimiter
	emailChanges      *windowLimiter
}

func newRateLimiters() *rateLimiters {
	return &rateLimiters{
		loginIP:           newWindowLimiter(10, 60*1000),
		loginAccount:      newAccountFailureLimiter(10, 60*60*1000, "Too many failed login attempts for this account"),
		loginCodeIP:       newWindowLimiter(10, 60*1000),
		loginCodeFailures: newWindowLimiter(1000, 60*60*1000),
		shareInvites:      newWindowLimiter(50, 60*60*1000),
		emailChanges:      newWindowLimiter(3, 60*60*1000),
	}
}

func (a *API) resetRateLimiters() {
	a.limiters = newRateLimiters()
}
