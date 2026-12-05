package services

import (
	"sync"
	"time"
)

const (
	// MaxLoginCodeAttempts is how many verifyLoginCode attempts a login code
	// allows. Once used up, the code is invalidated and a new one is needed.
	MaxLoginCodeAttempts = 5
	// MaxLoginCodeRequests is how many login codes may be requested per email
	// within LoginCodeRequestWindow.
	MaxLoginCodeRequests = 3
	// LoginCodeRequestWindow is the sliding window for MaxLoginCodeRequests.
	LoginCodeRequestWindow = 15 * time.Minute

	// attemptStateTTL is how long idle verify-attempt state is kept. It only
	// needs to outlive the code it protects (5 minutes).
	attemptStateTTL = time.Hour
	// sweepInterval is the minimum time between sweeps of stale entries.
	sweepInterval = 5 * time.Minute
)

// LoginAttemptTracker tracks login code requests and verification attempts
// per email. It is an interface so the in-memory implementation can later be
// replaced by one backed by the database.
type LoginAttemptTracker interface {
	// AllowCodeRequest records a login code request for email and reports
	// whether it is within the per-email request limit.
	AllowCodeRequest(email string) bool
	// BeginVerifyAttempt reserves one verification attempt for the email's
	// current code. It returns false if all attempts are used up.
	BeginVerifyAttempt(email string) bool
	// AttemptsExhausted reports whether the email's current code has no
	// verification attempts left.
	AttemptsExhausted(email string) bool
	// ResetVerifyAttempts clears attempt state, e.g. when a new code is
	// issued or a code is verified successfully.
	ResetVerifyAttempts(email string)
}

// MemoryLoginAttemptTracker is an in-memory LoginAttemptTracker. State is
// per process: it resets on restart and is not shared between instances.
type MemoryLoginAttemptTracker struct {
	mu sync.Mutex

	maxAttempts   int
	maxRequests   int
	requestWindow time.Duration
	now           func() time.Time

	attempts  map[string]*verifyAttempts
	requests  map[string][]time.Time
	lastSweep time.Time
}

type verifyAttempts struct {
	count    int
	lastSeen time.Time
}

// NewMemoryLoginAttemptTracker creates a tracker with the default limits.
func NewMemoryLoginAttemptTracker() *MemoryLoginAttemptTracker {
	return &MemoryLoginAttemptTracker{
		maxAttempts:   MaxLoginCodeAttempts,
		maxRequests:   MaxLoginCodeRequests,
		requestWindow: LoginCodeRequestWindow,
		now:           time.Now,
		attempts:      make(map[string]*verifyAttempts),
		requests:      make(map[string][]time.Time),
	}
}

// AllowCodeRequest implements LoginAttemptTracker.
func (t *MemoryLoginAttemptTracker) AllowCodeRequest(email string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	t.sweepLocked(now)

	recent := pruneBefore(t.requests[email], now.Add(-t.requestWindow))
	if len(recent) >= t.maxRequests {
		t.requests[email] = recent
		return false
	}
	t.requests[email] = append(recent, now)
	return true
}

// BeginVerifyAttempt implements LoginAttemptTracker.
func (t *MemoryLoginAttemptTracker) BeginVerifyAttempt(email string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	t.sweepLocked(now)

	a, ok := t.attempts[email]
	if !ok {
		a = &verifyAttempts{}
		t.attempts[email] = a
	}
	a.lastSeen = now
	if a.count >= t.maxAttempts {
		return false
	}
	a.count++
	return true
}

// AttemptsExhausted implements LoginAttemptTracker.
func (t *MemoryLoginAttemptTracker) AttemptsExhausted(email string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	a, ok := t.attempts[email]
	return ok && a.count >= t.maxAttempts
}

// ResetVerifyAttempts implements LoginAttemptTracker.
func (t *MemoryLoginAttemptTracker) ResetVerifyAttempts(email string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	delete(t.attempts, email)
}

// sweepLocked drops stale entries so memory stays bounded. Callers hold t.mu.
func (t *MemoryLoginAttemptTracker) sweepLocked(now time.Time) {
	if now.Sub(t.lastSweep) < sweepInterval {
		return
	}
	t.lastSweep = now

	for email, a := range t.attempts {
		if now.Sub(a.lastSeen) > attemptStateTTL {
			delete(t.attempts, email)
		}
	}
	cutoff := now.Add(-t.requestWindow)
	for email, times := range t.requests {
		if recent := pruneBefore(times, cutoff); len(recent) == 0 {
			delete(t.requests, email)
		} else {
			t.requests[email] = recent
		}
	}
}

// pruneBefore returns the timestamps after cutoff. times is in ascending order.
func pruneBefore(times []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	return times[i:]
}
