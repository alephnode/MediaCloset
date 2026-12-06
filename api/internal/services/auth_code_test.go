package services

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var sixDigits = regexp.MustCompile(`^[0-9]{6}$`)

func TestGenerateLoginCode_FormatAndDistribution(t *testing.T) {
	const n = 20000
	seen := make(map[string]struct{}, n)
	leadingZero := 0
	var digitCounts [6][10]int

	for range n {
		code := generateLoginCode()
		if !sixDigits.MatchString(code) {
			t.Fatalf("generateLoginCode() = %q, want exactly 6 digits", code)
		}
		seen[code] = struct{}{}
		if code[0] == '0' {
			leadingZero++
		}
		for i, c := range code {
			digitCounts[i][c-'0']++
		}
	}

	// Codes below 100000 must be zero-padded rather than shortened. About 10%
	// of codes start with 0; the bounds are many standard deviations wide.
	if leadingZero < n/20 || leadingZero > n*3/20 {
		t.Errorf("%d of %d codes start with 0, want about %d", leadingZero, n, n/10)
	}

	// With 1,000,000 possible codes, 20,000 draws should collide about 200
	// times. Far more collisions would mean a weak or constant source.
	if len(seen) < n-1000 {
		t.Errorf("only %d unique codes out of %d", len(seen), n)
	}

	// Every digit should appear in every position roughly 10% of the time.
	for pos := range digitCounts {
		for d, count := range digitCounts[pos] {
			if count < n/20 || count > n*3/20 {
				t.Errorf("digit %d appears %d times at position %d, want about %d", d, count, pos, n/10)
			}
		}
	}
}

func TestAuthService_RequestLoginCode_NewUserIsCreated(t *testing.T) {
	ctx := t.Context()
	auth, fake := newTestAuthService(t)

	before := time.Now()
	if err := auth.RequestLoginCode(ctx, "  New@Example.com "); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	after := time.Now()

	if got := fake.opCount("CreateUser"); got != 1 {
		t.Errorf("CreateUser called %d times, want 1", got)
	}

	// The code is stored under the normalized email
	code := fake.latestCode("new@example.com")
	if !sixDigits.MatchString(code) {
		t.Fatalf("stored code = %q, want 6 digits", code)
	}
	row, ok := fake.storedCode("new@example.com", code)
	if !ok {
		t.Fatal("login code was not stored")
	}
	if row.used {
		t.Error("new login code is already marked used")
	}

	// Expiry is 5 minutes from now (stored with second precision)
	earliest := before.Add(5 * time.Minute).Truncate(time.Second)
	latest := after.Add(5 * time.Minute)
	if row.expiresAt.Before(earliest) || row.expiresAt.After(latest) {
		t.Errorf("expiresAt = %v, want between %v and %v", row.expiresAt, earliest, latest)
	}
}

func TestAuthService_RequestLoginCode_ExistingUserIsReused(t *testing.T) {
	ctx := t.Context()
	auth, fake := newTestAuthService(t)
	fake.addUser("user@example.com", "existing-id")

	if err := auth.RequestLoginCode(ctx, "user@example.com"); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	if got := fake.opCount("CreateUser"); got != 0 {
		t.Errorf("CreateUser called %d times for an existing user, want 0", got)
	}
	if fake.latestCode("user@example.com") == "" {
		t.Error("expected a login code to be stored")
	}
}

func TestAuthService_RequestLoginCode_DevModeSucceeds(t *testing.T) {
	fake, client := newFakeHasura(t)
	auth := NewAuthService(client, nil, "test-secret", true)

	if err := auth.RequestLoginCode(t.Context(), "dev@example.com"); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	if fake.latestCode("dev@example.com") == "" {
		t.Error("expected a login code to be stored in dev mode")
	}
}

func TestAuthService_RequestLoginCode_HasuraFailures(t *testing.T) {
	tests := []struct {
		name       string
		failOp     string
		nullCreate bool
		wantErr    string
	}{
		{name: "user lookup fails", failOp: "GetUserByEmail", wantErr: "failed to get or create user"},
		{name: "user creation fails", failOp: "CreateUser", wantErr: "failed to get or create user"},
		{name: "user creation returns no row", nullCreate: true, wantErr: "failed to create user"},
		{name: "storing the code fails", failOp: "StoreLoginCode", wantErr: "failed to store login code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth, fake := newTestAuthService(t)
			if tt.failOp != "" {
				fake.setFail(tt.failOp)
			}
			fake.mu.Lock()
			fake.nullCreate = tt.nullCreate
			fake.mu.Unlock()

			err := auth.RequestLoginCode(t.Context(), "user@example.com")
			if err == nil {
				t.Fatal("RequestLoginCode() error = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("RequestLoginCode() error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestAuthService_VerifyLoginCode_Success(t *testing.T) {
	ctx := t.Context()
	auth, fake := newTestAuthService(t)
	email := "user@example.com"

	if err := auth.RequestLoginCode(ctx, email); err != nil {
		t.Fatalf("RequestLoginCode() error = %v", err)
	}
	code := fake.latestCode(email)

	token, user, err := auth.VerifyLoginCode(ctx, "User@Example.com", code)
	if err != nil {
		t.Fatalf("VerifyLoginCode() error = %v", err)
	}
	if user == nil || user.ID != "user-1" || user.Email != email {
		t.Fatalf("VerifyLoginCode() user = %+v, want user-1 <%s>", user, email)
	}
	if user.CreatedAt.IsZero() || user.UpdatedAt.IsZero() {
		t.Errorf("user timestamps not parsed: %+v", user)
	}

	// The returned token is valid for that user
	userID, tokenEmail, err := auth.ValidateToken(token)
	if err != nil {
		t.Fatalf("ValidateToken() on issued token error = %v", err)
	}
	if userID != "user-1" || tokenEmail != email {
		t.Errorf("ValidateToken() = (%q, %q), want (user-1, %q)", userID, tokenEmail, email)
	}

	// The code is marked used
	if row, ok := fake.storedCode(email, code); !ok || !row.used {
		t.Error("expected login code to be marked used after verification")
	}
}

func TestAuthService_VerifyLoginCode_Rejections(t *testing.T) {
	const email = "user@example.com"

	tests := []struct {
		name string
		// setup requests a code and returns the code to submit
		setup func(t *testing.T, auth *AuthService, fake *fakeHasura) string
	}{
		{
			name: "wrong code",
			setup: func(t *testing.T, auth *AuthService, fake *fakeHasura) string {
				t.Helper()
				return wrongCode(requestCode(t, auth, fake, email))
			},
		},
		{
			name: "no code was ever requested",
			setup: func(_ *testing.T, _ *AuthService, _ *fakeHasura) string {
				return "123456"
			},
		},
		{
			name: "expired code",
			setup: func(t *testing.T, auth *AuthService, fake *fakeHasura) string {
				t.Helper()
				code := requestCode(t, auth, fake, email)
				later := time.Now().Add(auth.codeExpiry + time.Minute)
				fake.setNow(func() time.Time { return later })
				return code
			},
		},
		{
			name: "already used code",
			setup: func(t *testing.T, auth *AuthService, fake *fakeHasura) string {
				t.Helper()
				code := requestCode(t, auth, fake, email)
				if _, _, err := auth.VerifyLoginCode(t.Context(), email, code); err != nil {
					t.Fatalf("first VerifyLoginCode() error = %v", err)
				}
				return code
			},
		},
		{
			name: "code issued for a different email",
			setup: func(t *testing.T, auth *AuthService, fake *fakeHasura) string {
				t.Helper()
				return requestCode(t, auth, fake, "other@example.com")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth, fake := newTestAuthService(t)
			code := tt.setup(t, auth, fake)

			token, user, err := auth.VerifyLoginCode(t.Context(), email, code)
			if err == nil {
				t.Fatal("VerifyLoginCode() error = nil, want rejection")
			}
			if !strings.Contains(err.Error(), "invalid or expired login code") {
				t.Errorf("VerifyLoginCode() error = %q, want invalid or expired", err)
			}
			if errors.Is(err, ErrTooManyVerifyAttempts) {
				t.Error("a single rejection should not lock the code out")
			}
			if token != "" || user != nil {
				t.Errorf("VerifyLoginCode() = (%q, %+v), want no token or user", token, user)
			}
		})
	}
}

// The real expiry and reuse checks run inside Hasura, and the code is marked
// used by the same mutation, so it must keep filtering on them.
func TestAuthService_VerifyLoginCode_MutationFiltersAndMarksUsed(t *testing.T) {
	auth, fake := newTestAuthService(t)
	_, _, _ = auth.VerifyLoginCode(t.Context(), "user@example.com", "123456")

	query := strings.Join(strings.Fields(fake.lastQuery("ConsumeLoginCode")), " ")
	for _, want := range []string{
		"mutation ConsumeLoginCode",
		"update_login_codes(",
		"email: {_eq: $email}",
		"code: {_eq: $code}",
		`expires_at: {_gt: "now()"}`,
		"used_at: {_is_null: true}",
		`_set: {used_at: "now()"}`,
		"affected_rows",
	} {
		if !strings.Contains(query, want) {
			t.Errorf("ConsumeLoginCode mutation is missing %q:\n%s", want, query)
		}
	}
}

// Two requests submitting the same code at once must not both log in.
func TestAuthService_VerifyLoginCode_ConcurrentUseSucceedsOnce(t *testing.T) {
	ctx := t.Context()
	auth, fake := newTestAuthService(t)
	email := "user@example.com"
	code := requestCode(t, auth, fake, email)

	// Within the attempt limit, so every request reaches Hasura
	const n = MaxLoginCodeAttempts
	var (
		wg        sync.WaitGroup
		start     = make(chan struct{})
		successes atomic.Int32
	)
	for range n {
		wg.Go(func() {
			<-start
			token, _, err := auth.VerifyLoginCode(ctx, email, code)
			if err == nil && token != "" {
				successes.Add(1)
			}
		})
	}
	close(start)
	wg.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("%d concurrent verifications of the same code succeeded, want exactly 1", got)
	}
	if got := fake.opCount("ConsumeLoginCode"); got != n {
		t.Errorf("ConsumeLoginCode called %d times, want %d", got, n)
	}
}

// A malformed Hasura response fails the login rather than being read as success.
func TestAuthService_VerifyLoginCode_MalformedConsumeResponse(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "missing update_login_codes", body: `{"data":{}}`},
		{name: "missing affected_rows", body: `{"data":{"update_login_codes":{}}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(server.Close)
			auth := NewAuthService(NewHasuraClient(server.URL, ""), nil, testJWTSecret, false)

			token, user, err := auth.VerifyLoginCode(t.Context(), "user@example.com", "123456")
			if err == nil || !strings.Contains(err.Error(), "failed to verify login code") {
				t.Fatalf("VerifyLoginCode() error = %v, want verify failure", err)
			}
			if token != "" || user != nil {
				t.Errorf("VerifyLoginCode() = (%q, %+v), want no token or user", token, user)
			}
		})
	}
}

func TestAuthService_VerifyLoginCode_HasuraFailures(t *testing.T) {
	const email = "user@example.com"

	t.Run("verification mutation fails", func(t *testing.T) {
		auth, fake := newTestAuthService(t)
		fake.setFail("ConsumeLoginCode")

		_, _, err := auth.VerifyLoginCode(t.Context(), email, "123456")
		if err == nil || !strings.Contains(err.Error(), "failed to verify login code") {
			t.Fatalf("VerifyLoginCode() error = %v, want verify failure", err)
		}
		if !errors.Is(err, ErrUpstream) {
			t.Errorf("VerifyLoginCode() error = %v, want it to wrap ErrUpstream", err)
		}
	})

	t.Run("user lookup fails after a valid code", func(t *testing.T) {
		auth, fake := newTestAuthService(t)
		storeCode(t, auth, email, "123456")
		fake.setFail("GetUserByEmail")

		_, _, err := auth.VerifyLoginCode(t.Context(), email, "123456")
		if err == nil || !strings.Contains(err.Error(), "failed to get user") {
			t.Fatalf("VerifyLoginCode() error = %v, want user lookup failure", err)
		}
	})

	t.Run("valid code without a user", func(t *testing.T) {
		auth, _ := newTestAuthService(t)
		storeCode(t, auth, email, "123456")

		_, _, err := auth.VerifyLoginCode(t.Context(), email, "123456")
		if err == nil || !strings.Contains(err.Error(), "user not found") {
			t.Fatalf("VerifyLoginCode() error = %v, want user not found", err)
		}
	})

	t.Run("lockout still applies when invalidation fails", func(t *testing.T) {
		auth, fake := newTestAuthService(t)
		code := requestCode(t, auth, fake, email)
		fake.setFail("InvalidateLoginCodes")

		var err error
		for range MaxLoginCodeAttempts {
			_, _, err = auth.VerifyLoginCode(t.Context(), email, wrongCode(code))
		}
		if !errors.Is(err, ErrTooManyVerifyAttempts) {
			t.Fatalf("last attempt error = %v, want %v", err, ErrTooManyVerifyAttempts)
		}
	})
}

// Verifying a code and marking it used are one mutation, so if marking it used
// fails the login fails too, and the code is left unused for a retry.
func TestAuthService_VerifyLoginCode_MarkUsedFailureFailsLogin(t *testing.T) {
	ctx := t.Context()
	auth, fake := newTestAuthService(t)
	email := "user@example.com"
	code := requestCode(t, auth, fake, email)
	fake.setFail("ConsumeLoginCode")

	token, user, err := auth.VerifyLoginCode(ctx, email, code)
	if err == nil {
		t.Fatal("VerifyLoginCode() error = nil, want failure when the code can't be marked used")
	}
	if token != "" || user != nil {
		t.Errorf("VerifyLoginCode() = (%q, %+v), want no token or user", token, user)
	}
	if row, ok := fake.storedCode(email, code); !ok || row.used {
		t.Error("expected the login code to stay unused")
	}
}

func TestAuthService_GetUserByID(t *testing.T) {
	auth, fake := newTestAuthService(t)
	fake.addUser("user@example.com", "user-42")

	t.Run("found", func(t *testing.T) {
		user, err := auth.GetUserByID(t.Context(), "user-42")
		if err != nil {
			t.Fatalf("GetUserByID() error = %v", err)
		}
		if user == nil || user.ID != "user-42" || user.Email != "user@example.com" {
			t.Fatalf("GetUserByID() = %+v, want user-42", user)
		}
		wantCreated := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
		if !user.CreatedAt.Equal(wantCreated) {
			t.Errorf("CreatedAt = %v, want %v", user.CreatedAt, wantCreated)
		}
		if user.UpdatedAt.IsZero() {
			t.Error("UpdatedAt was not parsed")
		}
	})

	t.Run("not found", func(t *testing.T) {
		user, err := auth.GetUserByID(t.Context(), "missing")
		if err != nil || user != nil {
			t.Fatalf("GetUserByID() = (%+v, %v), want (nil, nil)", user, err)
		}
	})

	t.Run("hasura error", func(t *testing.T) {
		auth, fake := newTestAuthService(t)
		fake.setFail("GetUserByID")
		if _, err := auth.GetUserByID(t.Context(), "user-42"); err == nil {
			t.Fatal("GetUserByID() error = nil, want an error")
		}
	})
}

// requestCode requests a login code for email and returns it.
func requestCode(t *testing.T, auth *AuthService, fake *fakeHasura, email string) string {
	t.Helper()
	if err := auth.RequestLoginCode(t.Context(), email); err != nil {
		t.Fatalf("RequestLoginCode(%q) error = %v", email, err)
	}
	return fake.latestCode(email)
}

// storeCode stores a login code directly, without creating a user.
func storeCode(t *testing.T, auth *AuthService, email, code string) {
	t.Helper()
	if err := auth.storeLoginCode(t.Context(), email, code, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("storeLoginCode() error = %v", err)
	}
}
