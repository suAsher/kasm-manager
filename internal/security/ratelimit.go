package security

import (
	"sync"
	"time"
)

type loginAttempts struct {
	failures    []time.Time
	lockedUntil time.Time
}

type LoginLimiter struct {
	mu          sync.Mutex
	attempts    map[string]loginAttempts
	maxFailures int
	window      time.Duration
	lockout     time.Duration
	now         func() time.Time
}

func NewLoginLimiter(
	maxFailures int,
	window time.Duration,
	lockout time.Duration,
	now func() time.Time,
) *LoginLimiter {
	return &LoginLimiter{
		attempts:    make(map[string]loginAttempts),
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
		now:         now,
	}
}

func (limiter *LoginLimiter) Validate() bool {
	return limiter.maxFailures > 0 &&
		limiter.window > 0 &&
		limiter.lockout > 0 &&
		limiter.now != nil
}

func (limiter *LoginLimiter) Allow(key string) (bool, time.Duration) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	now := limiter.now()
	attempts := limiter.prune(limiter.attempts[key], now)
	if now.Before(attempts.lockedUntil) {
		limiter.attempts[key] = attempts
		return false, attempts.lockedUntil.Sub(now)
	}
	attempts.lockedUntil = time.Time{}
	limiter.attempts[key] = attempts
	return true, 0
}

func (limiter *LoginLimiter) RecordFailure(key string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()

	now := limiter.now()
	attempts := limiter.prune(limiter.attempts[key], now)
	attempts.failures = append(attempts.failures, now)
	if len(attempts.failures) >= limiter.maxFailures {
		attempts.lockedUntil = now.Add(limiter.lockout)
	}
	limiter.attempts[key] = attempts
}

func (limiter *LoginLimiter) Reset(key string) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	delete(limiter.attempts, key)
}

func (limiter *LoginLimiter) prune(attempts loginAttempts, now time.Time) loginAttempts {
	cutoff := now.Add(-limiter.window)
	filtered := make([]time.Time, 0, len(attempts.failures))
	for _, failure := range attempts.failures {
		if !failure.Before(cutoff) {
			filtered = append(filtered, failure)
		}
	}
	attempts.failures = filtered
	return attempts
}
