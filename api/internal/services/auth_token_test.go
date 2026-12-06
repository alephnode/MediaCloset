package services

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testJWTSecret = "test-secret"

func newTokenOnlyAuthService() *AuthService {
	// ValidateToken and generateToken never call Hasura
	return NewAuthService(nil, nil, testJWTSecret, false)
}

// signTestToken signs claims for user-1 with the given method and key.
func signTestToken(t *testing.T, method jwt.SigningMethod, key interface{}, mutate func(*Claims)) string {
	t.Helper()
	now := time.Now()
	claims := &Claims{
		UserID: "user-1",
		Email:  "user@example.com",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			IssuedAt:  jwt.NewNumericDate(now),
			Issuer:    "mediacloset",
		},
	}
	if mutate != nil {
		mutate(claims)
	}
	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}
	return token
}

func TestAuthService_GenerateToken_Claims(t *testing.T) {
	auth := newTokenOnlyAuthService()

	before := time.Now().Truncate(time.Second)
	tokenString, err := auth.generateToken("user-1", "user@example.com")
	if err != nil {
		t.Fatalf("generateToken() error = %v", err)
	}
	after := time.Now()

	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(*jwt.Token) (interface{}, error) {
		return []byte(testJWTSecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !token.Valid {
		t.Fatalf("ParseWithClaims() error = %v, valid = %v", err, token != nil && token.Valid)
	}

	if claims.UserID != "user-1" || claims.Email != "user@example.com" {
		t.Errorf("claims = (%q, %q), want (user-1, user@example.com)", claims.UserID, claims.Email)
	}
	if claims.Issuer != "mediacloset" {
		t.Errorf("Issuer = %q, want mediacloset", claims.Issuer)
	}
	if claims.IssuedAt == nil || claims.ExpiresAt == nil {
		t.Fatalf("missing iat or exp: %+v", claims.RegisteredClaims)
	}
	iat := claims.IssuedAt.Time
	if iat.Before(before) || iat.After(after) {
		t.Errorf("IssuedAt = %v, want between %v and %v", iat, before, after)
	}
	if lifetime := claims.ExpiresAt.Sub(iat); lifetime < 24*time.Hour-time.Second || lifetime > 24*time.Hour+time.Second {
		t.Errorf("token lifetime = %v, want 24h", lifetime)
	}
}

func TestAuthService_ValidateToken_AcceptsIssuedToken(t *testing.T) {
	auth := newTokenOnlyAuthService()
	token, err := auth.generateToken("user-1", "user@example.com")
	if err != nil {
		t.Fatalf("generateToken() error = %v", err)
	}

	userID, email, err := auth.ValidateToken(token)
	if err != nil {
		t.Fatalf("ValidateToken() error = %v", err)
	}
	if userID != "user-1" || email != "user@example.com" {
		t.Errorf("ValidateToken() = (%q, %q), want (user-1, user@example.com)", userID, email)
	}
}

func TestAuthService_ValidateToken_Rejects(t *testing.T) {
	auth := newTokenOnlyAuthService()
	secret := []byte(testJWTSecret)

	valid := signTestToken(t, jwt.SigningMethodHS256, secret, nil)
	parts := strings.Split(valid, ".")

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey() error = %v", err)
	}

	// A payload claiming a different user, with the original signature
	forgedPayload := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"userId":"admin","email":"admin@example.com","exp":9999999999}`))

	// Flip the first character of the signature
	sig := []byte(parts[2])
	if sig[0] == 'A' {
		sig[0] = 'B'
	} else {
		sig[0] = 'A'
	}

	tests := []struct {
		name    string
		token   string
		wantErr string // optional substring of the error
	}{
		{
			name: "expired",
			token: signTestToken(t, jwt.SigningMethodHS256, secret, func(c *Claims) {
				c.IssuedAt = jwt.NewNumericDate(time.Now().Add(-25 * time.Hour))
				c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
			}),
		},
		{
			name: "not valid yet",
			token: signTestToken(t, jwt.SigningMethodHS256, secret, func(c *Claims) {
				c.NotBefore = jwt.NewNumericDate(time.Now().Add(time.Hour))
			}),
		},
		{name: "tampered signature", token: parts[0] + "." + parts[1] + "." + string(sig)},
		{name: "tampered payload", token: parts[0] + "." + forgedPayload + "." + parts[2]},
		{name: "signature removed", token: parts[0] + "." + parts[1] + "."},
		{name: "wrong secret", token: signTestToken(t, jwt.SigningMethodHS256, []byte("other-secret"), nil)},
		{
			name:    "alg none",
			token:   signTestToken(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, nil),
			wantErr: "signing method none is invalid",
		},
		{
			name:    "RS256",
			token:   signTestToken(t, jwt.SigningMethodRS256, rsaKey, nil),
			wantErr: "signing method RS256 is invalid",
		},
		{
			// Same secret, but only the HS256 that generateToken uses is allowed
			name:    "HS512 with the same secret",
			token:   signTestToken(t, jwt.SigningMethodHS512, secret, nil),
			wantErr: "signing method HS512 is invalid",
		},
		{
			name:    "HS384 with the same secret",
			token:   signTestToken(t, jwt.SigningMethodHS384, secret, nil),
			wantErr: "signing method HS384 is invalid",
		},
		{
			name:    "wrong issuer",
			token:   signTestToken(t, jwt.SigningMethodHS256, secret, func(c *Claims) { c.Issuer = "someone-else" }),
			wantErr: "token has invalid issuer",
		},
		{
			name:    "missing issuer",
			token:   signTestToken(t, jwt.SigningMethodHS256, secret, func(c *Claims) { c.Issuer = "" }),
			wantErr: "iss claim is required",
		},
		{
			name:    "missing exp",
			token:   signTestToken(t, jwt.SigningMethodHS256, secret, func(c *Claims) { c.ExpiresAt = nil }),
			wantErr: "token is missing required claim: exp claim is required",
		},
		{name: "empty string", token: ""},
		{name: "not a JWT", token: "not-a-jwt"},
		{name: "two segments", token: parts[0] + "." + parts[1]},
		{name: "four segments", token: valid + ".extra"},
		{name: "invalid base64", token: "!!!.@@@.###"},
		{name: "header is not JSON", token: base64.RawURLEncoding.EncodeToString([]byte("nope")) + "." + parts[1] + "." + parts[2]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID, email, err := auth.ValidateToken(tt.token)
			if err == nil {
				t.Fatalf("ValidateToken() = (%q, %q, nil), want an error", userID, email)
			}
			if tt.wantErr != "" && !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ValidateToken() error = %q, want it to contain %q", err, tt.wantErr)
			}
			if userID != "" || email != "" {
				t.Errorf("ValidateToken() returned claims (%q, %q) alongside an error", userID, email)
			}
		})
	}
}
