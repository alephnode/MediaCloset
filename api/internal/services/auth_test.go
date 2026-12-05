package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeHasura is an in-memory stand-in for the Hasura login_codes and users
// tables, served over httptest.
type fakeHasura struct {
	mu          sync.Mutex
	codes       map[string]map[string]bool // email -> code -> used
	latest      map[string]string          // email -> most recently stored code
	invalidated int
	ops         map[string]int
}

func newFakeHasura(t *testing.T) (*fakeHasura, *HasuraClient) {
	t.Helper()
	f := &fakeHasura{
		codes:  make(map[string]map[string]bool),
		latest: make(map[string]string),
		ops:    make(map[string]int),
	}
	server := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(server.Close)
	return f, NewHasuraClient(server.URL, "")
}

func (f *fakeHasura) handle(w http.ResponseWriter, r *http.Request) {
	var req GraphQLRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops[req.OperationName]++

	email, _ := req.Variables["email"].(string)
	code, _ := req.Variables["code"].(string)
	user := map[string]interface{}{"id": "user-1", "email": email}

	var data map[string]interface{}
	switch req.OperationName {
	case "GetUserByEmail":
		data = map[string]interface{}{"users": []interface{}{user}}
	case "StoreLoginCode":
		if f.codes[email] == nil {
			f.codes[email] = make(map[string]bool)
		}
		f.codes[email][code] = false
		f.latest[email] = code
		data = map[string]interface{}{"insert_login_codes_one": map[string]interface{}{"id": "code-id"}}
	case "VerifyLoginCode":
		var rows []interface{}
		if used, ok := f.codes[email][code]; ok && !used {
			rows = append(rows, map[string]interface{}{"id": "code-id"})
		}
		data = map[string]interface{}{"login_codes": rows}
	case "MarkCodeAsUsed":
		if _, ok := f.codes[email][code]; ok {
			f.codes[email][code] = true
		}
		data = map[string]interface{}{"update_login_codes": map[string]interface{}{"affected_rows": 1}}
	case "InvalidateLoginCodes":
		f.invalidated++
		for c := range f.codes[email] {
			f.codes[email][c] = true
		}
		data = map[string]interface{}{"update_login_codes": map[string]interface{}{"affected_rows": 1}}
	default:
		http.Error(w, "unexpected operation "+req.OperationName, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(GraphQLResponse{Data: data})
}

func (f *fakeHasura) latestCode(email string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.latest[email]
}

func (f *fakeHasura) opCount(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ops[op]
}

func newTestAuthService(t *testing.T) (*AuthService, *fakeHasura) {
	t.Helper()
	fake, client := newFakeHasura(t)
	return NewAuthService(client, nil, "test-secret", false), fake
}

// wrongCode returns a code that differs from code.
func wrongCode(code string) string {
	if code == "000000" {
		return "111111"
	}
	return "000000"
}

func TestAuthService_VerifyLoginCode_LockoutAfterFiveFailures(t *testing.T) {
	ctx := context.Background()
	auth, fake := newTestAuthService(t)
	email := "user@example.com"

	if err := auth.RequestLoginCode(ctx, email); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	code := fake.latestCode(email)

	for i := 1; i <= MaxLoginCodeAttempts; i++ {
		_, _, err := auth.VerifyLoginCode(ctx, email, wrongCode(code))
		if err == nil {
			t.Fatalf("attempt %d: expected wrong code to fail", i)
		}
		if i < MaxLoginCodeAttempts && errors.Is(err, ErrTooManyVerifyAttempts) {
			t.Fatalf("attempt %d: locked out too early", i)
		}
	}

	// 6th attempt fails even with the correct code
	_, _, err := auth.VerifyLoginCode(ctx, email, code)
	if !errors.Is(err, ErrTooManyVerifyAttempts) {
		t.Fatalf("6th attempt with correct code: error = %v, want %v", err, ErrTooManyVerifyAttempts)
	}

	// The code was also invalidated in Hasura
	if got := fake.opCount("InvalidateLoginCodes"); got != 1 {
		t.Errorf("InvalidateLoginCodes called %d times, want 1", got)
	}

	// A newly requested code works
	if err := auth.RequestLoginCode(ctx, email); err != nil {
		t.Fatalf("RequestLoginCode() after lockout error = %v", err)
	}
	newCode := fake.latestCode(email)
	token, user, err := auth.VerifyLoginCode(ctx, email, newCode)
	if err != nil {
		t.Fatalf("VerifyLoginCode() with new code error = %v", err)
	}
	if token == "" || user == nil || user.ID != "user-1" {
		t.Errorf("VerifyLoginCode() = (%q, %+v), want token and user-1", token, user)
	}
}

func TestAuthService_VerifyLoginCode_EmailIsNormalized(t *testing.T) {
	ctx := context.Background()
	auth, fake := newTestAuthService(t)

	if err := auth.RequestLoginCode(ctx, "user@example.com"); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	code := fake.latestCode("user@example.com")

	// Varying case/whitespace counts against the same email
	variants := []string{"USER@example.com", " user@example.com", "User@Example.com", "user@EXAMPLE.com ", "uSer@example.com"}
	for _, v := range variants {
		_, _, _ = auth.VerifyLoginCode(ctx, v, wrongCode(code))
	}
	if _, _, err := auth.VerifyLoginCode(ctx, "user@example.com", code); !errors.Is(err, ErrTooManyVerifyAttempts) {
		t.Fatalf("expected lockout across email variants, got %v", err)
	}
}

func TestAuthService_VerifyLoginCode_SuccessClearsAttempts(t *testing.T) {
	ctx := context.Background()
	auth, fake := newTestAuthService(t)
	email := "user@example.com"

	if err := auth.RequestLoginCode(ctx, email); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	code := fake.latestCode(email)

	for i := 0; i < MaxLoginCodeAttempts-1; i++ {
		_, _, _ = auth.VerifyLoginCode(ctx, email, wrongCode(code))
	}
	if _, _, err := auth.VerifyLoginCode(ctx, email, code); err != nil {
		t.Fatalf("VerifyLoginCode() on 5th attempt with correct code error = %v", err)
	}
	if auth.attempts.AttemptsExhausted(email) {
		t.Error("expected attempt state to be cleared after successful verification")
	}
}

func TestAuthService_RequestLoginCode_PerEmailLimit(t *testing.T) {
	ctx := context.Background()
	auth, fake := newTestAuthService(t)

	for i := 1; i <= MaxLoginCodeRequests; i++ {
		if err := auth.RequestLoginCode(ctx, "user@example.com"); err != nil {
			t.Fatalf("request %d: error = %v", i, err)
		}
	}

	// 4th within the window is rejected without storing or sending a code
	err := auth.RequestLoginCode(ctx, "User@Example.com")
	if !errors.Is(err, ErrTooManyCodeRequests) {
		t.Fatalf("4th request: error = %v, want %v", err, ErrTooManyCodeRequests)
	}
	if got := fake.opCount("StoreLoginCode"); got != MaxLoginCodeRequests {
		t.Errorf("StoreLoginCode called %d times, want %d", got, MaxLoginCodeRequests)
	}

	// Another email is unaffected
	if err := auth.RequestLoginCode(ctx, "other@example.com"); err != nil {
		t.Errorf("other email: error = %v", err)
	}
}

func TestMemoryLoginAttemptTracker_RequestWindowSlides(t *testing.T) {
	now := time.Now()
	tr := NewMemoryLoginAttemptTracker()
	tr.now = func() time.Time { return now }

	for i := 0; i < MaxLoginCodeRequests; i++ {
		if !tr.AllowCodeRequest("a@example.com") {
			t.Fatalf("request %d unexpectedly denied", i+1)
		}
	}
	if tr.AllowCodeRequest("a@example.com") {
		t.Fatal("4th request within window unexpectedly allowed")
	}

	now = now.Add(LoginCodeRequestWindow + time.Second)
	if !tr.AllowCodeRequest("a@example.com") {
		t.Fatal("request after window unexpectedly denied")
	}
}

func TestMemoryLoginAttemptTracker_SweepsStaleEntries(t *testing.T) {
	now := time.Now()
	tr := NewMemoryLoginAttemptTracker()
	tr.now = func() time.Time { return now }

	tr.AllowCodeRequest("a@example.com")
	tr.BeginVerifyAttempt("a@example.com")

	now = now.Add(2 * attemptStateTTL)
	tr.AllowCodeRequest("b@example.com") // triggers a sweep

	tr.mu.Lock()
	defer tr.mu.Unlock()
	if _, ok := tr.requests["a@example.com"]; ok {
		t.Error("expected stale request entry to be swept")
	}
	if _, ok := tr.attempts["a@example.com"]; ok {
		t.Error("expected stale attempt entry to be swept")
	}
}
