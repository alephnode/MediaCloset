package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const testAPIKey = "test-api-key-12345"

const (
	missingKeyBody = "{\"error\":\"Missing X-API-Key header\"}\n"
	invalidKeyBody = "{\"error\":\"Invalid API key\"}\n"
)

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
}

type authCase struct {
	name           string
	method         string
	path           string
	apiKeyHeader   string
	expectedStatus int
	expectedBody   string
}

func runAuthCases(t *testing.T, handler http.Handler, tests []authCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.method
			if method == "" {
				method = http.MethodGet
			}
			req := httptest.NewRequestWithContext(t.Context(), method, tt.path, nil)
			if tt.apiKeyHeader != "" {
				req.Header.Set("X-API-Key", tt.apiKeyHeader)
			}

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != tt.expectedStatus {
				t.Errorf("Expected status %d, got %d", tt.expectedStatus, rr.Code)
			}
			if rr.Body.String() != tt.expectedBody {
				t.Errorf("Expected body %q, got %q", tt.expectedBody, rr.Body.String())
			}
		})
	}
}

func TestAPIKeyAuth(t *testing.T) {
	handler := APIKeyAuth(testAPIKey, false)(okHandler())

	runAuthCases(t, handler, []authCase{
		{
			name:           "Valid API key should succeed",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   testAPIKey,
			expectedStatus: http.StatusOK,
			expectedBody:   "OK",
		},
		{
			name:           "Missing API key should fail",
			method:         http.MethodPost,
			path:           "/query",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   missingKeyBody,
		},
		{
			name:           "Invalid API key should fail",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "wrong-key",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
		{
			name:           "Key differing only in case should fail",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "TEST-API-KEY-12345",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
		{
			name:           "Prefix of the real key should fail",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "test-api-key",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
		{
			name:           "Health endpoint should bypass auth",
			path:           "/health",
			expectedStatus: http.StatusOK,
			expectedBody:   "OK",
		},
		{
			name:           "Playground path requires key in production",
			path:           "/",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   missingKeyBody,
		},
	})
}

func TestAPIKeyAuthDevelopmentMode(t *testing.T) {
	handler := APIKeyAuth(testAPIKey, true)(okHandler())

	runAuthCases(t, handler, []authCase{
		{
			name:           "Playground (GET /) is open in development",
			path:           "/",
			expectedStatus: http.StatusOK,
			expectedBody:   "OK",
		},
		{
			name:           "POST / still requires key in development",
			method:         http.MethodPost,
			path:           "/",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   missingKeyBody,
		},
		{
			name:           "Health endpoint should bypass auth",
			path:           "/health",
			expectedStatus: http.StatusOK,
			expectedBody:   "OK",
		},
		{
			name:           "Missing key on /query fails in development",
			method:         http.MethodPost,
			path:           "/query",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   missingKeyBody,
		},
		{
			name:           "GET /query without key fails in development",
			path:           "/query",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   missingKeyBody,
		},
		{
			name:           "Wrong key on /query fails in development",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "wrong-key",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
		{
			name:           "Key differing only in case fails in development",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "TEST-API-KEY-12345",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
		{
			name:           "Valid key on /query succeeds in development",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   testAPIKey,
			expectedStatus: http.StatusOK,
			expectedBody:   "OK",
		},
	})
}

func TestAPIKeyAuthEmptyConfiguredKeyRejectsAll(t *testing.T) {
	handler := APIKeyAuth("", false)(okHandler())

	runAuthCases(t, handler, []authCase{
		{
			name:           "Any key is rejected when no key is configured",
			method:         http.MethodPost,
			path:           "/query",
			apiKeyHeader:   "anything",
			expectedStatus: http.StatusUnauthorized,
			expectedBody:   invalidKeyBody,
		},
	})
}
