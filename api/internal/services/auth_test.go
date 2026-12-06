package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// fakeHasura is an in-memory stand-in for the Hasura login_codes and users
// tables, served over httptest. It applies the same filters as the real
// VerifyLoginCode query (matching code, not expired, not used), using now as
// the clock so expiry can be tested without sleeping.
type fakeHasura struct {
	mu          sync.Mutex
	codes       map[string]map[string]*fakeLoginCode // email -> code -> row
	latest      map[string]string                    // email -> most recently stored code
	users       map[string]string                    // email -> user ID
	invalidated int
	ops         map[string]int
	queries     map[string]string // operation -> last query text
	fail        map[string]bool   // operations that return a GraphQL error
	nullCreate  bool              // CreateUser returns null instead of a row
	now         func() time.Time
}

type fakeLoginCode struct {
	used      bool
	expiresAt time.Time
}

func newFakeHasura(t *testing.T) (*fakeHasura, *HasuraClient) {
	t.Helper()
	f := &fakeHasura{
		codes:   make(map[string]map[string]*fakeLoginCode),
		latest:  make(map[string]string),
		users:   make(map[string]string),
		ops:     make(map[string]int),
		queries: make(map[string]string),
		fail:    make(map[string]bool),
		now:     time.Now,
	}
	server := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(server.Close)
	return f, NewHasuraClient(server.URL, "")
}

func fakeUserRow(id, email string) map[string]interface{} {
	return map[string]interface{}{
		"id":         id,
		"email":      email,
		"created_at": "2024-01-02T03:04:05Z",
		"updated_at": "2024-06-07T08:09:10Z",
	}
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
	f.queries[req.OperationName] = req.Query

	w.Header().Set("Content-Type", "application/json")
	if f.fail[req.OperationName] {
		_ = json.NewEncoder(w).Encode(GraphQLResponse{
			Errors: []map[string]interface{}{{"message": "simulated failure"}},
		})
		return
	}

	email, _ := req.Variables["email"].(string)
	code, _ := req.Variables["code"].(string)

	var data map[string]interface{}
	switch req.OperationName {
	case "GetUserByEmail":
		rows := []interface{}{}
		if id, ok := f.users[email]; ok {
			rows = append(rows, fakeUserRow(id, email))
		}
		data = map[string]interface{}{"users": rows}
	case "GetUserByID":
		id, _ := req.Variables["id"].(string)
		var row interface{}
		for e, uid := range f.users {
			if uid == id {
				row = fakeUserRow(uid, e)
			}
		}
		data = map[string]interface{}{"users_by_pk": row}
	case "CreateUser":
		if f.nullCreate {
			data = map[string]interface{}{"insert_users_one": nil}
			break
		}
		id := fmt.Sprintf("user-%d", len(f.users)+1)
		f.users[email] = id
		data = map[string]interface{}{"insert_users_one": fakeUserRow(id, email)}
	case "StoreLoginCode":
		expiresAt, err := time.Parse(time.RFC3339, fmt.Sprint(req.Variables["expires_at"]))
		if err != nil {
			http.Error(w, "bad expires_at: "+err.Error(), http.StatusBadRequest)
			return
		}
		if f.codes[email] == nil {
			f.codes[email] = make(map[string]*fakeLoginCode)
		}
		f.codes[email][code] = &fakeLoginCode{expiresAt: expiresAt}
		f.latest[email] = code
		data = map[string]interface{}{"insert_login_codes_one": map[string]interface{}{"id": "code-id"}}
	case "VerifyLoginCode":
		rows := []interface{}{}
		if c, ok := f.codes[email][code]; ok && !c.used && c.expiresAt.After(f.now()) {
			rows = append(rows, map[string]interface{}{"id": "code-id"})
		}
		data = map[string]interface{}{"login_codes": rows}
	case "MarkCodeAsUsed":
		if c, ok := f.codes[email][code]; ok {
			c.used = true
		}
		data = map[string]interface{}{"update_login_codes": map[string]interface{}{"affected_rows": 1}}
	case "InvalidateLoginCodes":
		f.invalidated++
		for _, c := range f.codes[email] {
			c.used = true
		}
		data = map[string]interface{}{"update_login_codes": map[string]interface{}{"affected_rows": 1}}
	default:
		http.Error(w, "unexpected operation "+req.OperationName, http.StatusBadRequest)
		return
	}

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

func (f *fakeHasura) setFail(op string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[op] = true
}

func (f *fakeHasura) setNow(now func() time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

func (f *fakeHasura) addUser(email, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users[email] = id
}

func (f *fakeHasura) lastQuery(op string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[op]
}

// storedCode returns a copy of the stored login code row, if any.
func (f *fakeHasura) storedCode(email, code string) (fakeLoginCode, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.codes[email][code]
	if !ok {
		return fakeLoginCode{}, false
	}
	return *c, true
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
