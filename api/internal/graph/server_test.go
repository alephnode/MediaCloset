package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/complexity"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/vektah/gqlparser/v2"

	"mediacloset/api/internal/services"
)

type gqlResponse struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// newTestHandler builds the production handler stack around a resolver.
func newTestHandler(t *testing.T, resolver *Resolver, isDevelopment bool) http.Handler {
	t.Helper()
	srv := NewServer(NewExecutableSchema(Config{Resolvers: resolver}), isDevelopment)
	return middleware.RequestID(srv)
}

func doQuery(t *testing.T, h http.Handler, query string) (gqlResponse, string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/query", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	raw := rec.Body.String()
	var resp gqlResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response (status %d): %v\n%s", rec.Code, err, raw)
	}
	return resp, raw
}

const introspectionQuery = `{ __schema { queryType { name } } }`

func TestIntrospection_DisabledInProduction(t *testing.T) {
	resp, raw := doQuery(t, newTestHandler(t, &Resolver{}, false), introspectionQuery)
	if len(resp.Errors) == 0 {
		t.Fatalf("expected introspection to be rejected in production, got %s", raw)
	}
	if !strings.Contains(strings.ToLower(resp.Errors[0].Message), "introspection") {
		t.Errorf("unexpected error message: %q", resp.Errors[0].Message)
	}
}

func TestIntrospection_EnabledInDevelopment(t *testing.T) {
	resp, raw := doQuery(t, newTestHandler(t, &Resolver{}, true), introspectionQuery)
	if len(resp.Errors) != 0 {
		t.Fatalf("expected introspection to succeed in development, got %s", raw)
	}
	if !strings.Contains(string(resp.Data["__schema"]), `"Query"`) {
		t.Errorf("expected schema data, got %s", raw)
	}
}

// largestIOSQuery is GetUserAlbumsPaginated from
// ios/MediaCloset/Networking/MediaClosetAPIClient.swift, the most expensive
// operation the iOS app sends.
const largestIOSQuery = `query GetUserAlbumsPaginated($userId: String!, $pagination: PaginationInput, $sort: SortInput, $search: String) {
  userAlbumsPaginated(userId: $userId, pagination: $pagination, sort: $sort, search: $search) {
    items { id artist album year label color_variants genres coverUrl size createdAt updatedAt }
    pageInfo { hasNextPage totalCount }
  }
}`

func TestComplexityLimit_AllowsLargestIOSQuery(t *testing.T) {
	es := NewExecutableSchema(Config{Resolvers: &Resolver{}})
	doc, errs := gqlparser.LoadQueryWithRules(es.Schema(), largestIOSQuery, nil)
	if errs != nil {
		t.Fatal(errs)
	}
	got := complexity.Calculate(context.Background(), es, doc.Operations[0], nil)
	if got > ComplexityLimit {
		t.Fatalf("iOS query complexity %d exceeds limit %d", got, ComplexityLimit)
	}
}

func TestComplexityLimit_RejectsExpensiveQuery(t *testing.T) {
	// Alias the same expensive field many times to blow past the limit.
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, ` a%d: userAlbumsPaginated(userId: "u") { items { id artist album year label color_variants genres coverUrl size createdAt updatedAt } pageInfo { hasNextPage totalCount } }`, i)
	}
	b.WriteString("}")

	// No Hasura client: the request must be rejected before any resolver runs.
	resp, raw := doQuery(t, newTestHandler(t, &Resolver{}, false), b.String())
	if len(resp.Errors) == 0 {
		t.Fatalf("expected complexity error, got %s", raw)
	}
	if !strings.Contains(resp.Errors[0].Message, "exceeds the limit") {
		t.Errorf("unexpected error message: %q", resp.Errors[0].Message)
	}
}

// newFailingHasura returns a Hasura client whose upstream always responds with
// a 500 HTML error page, as it does when the project is hibernated.
func newFailingHasura(t *testing.T) *services.HasuraClient {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body><h1>Internal Server Error</h1><p>secret-upstream-detail</p></body></html>"))
	}))
	t.Cleanup(upstream.Close)
	return services.NewHasuraClient(upstream.URL, "test-admin-secret")
}

func assertNoUpstreamLeak(t *testing.T, raw string) {
	t.Helper()
	for _, s := range []string{"<html", "DOCTYPE", "secret-upstream-detail", "500", "127.0.0.1"} {
		if strings.Contains(raw, s) {
			t.Errorf("response leaks upstream detail %q: %s", s, raw)
		}
	}
	if !strings.Contains(raw, GenericErrorMessage) {
		t.Errorf("expected generic message %q in response: %s", GenericErrorMessage, raw)
	}
}

func TestHasuraHTMLError_PayloadErrorIsGeneric(t *testing.T) {
	hasura := newFailingHasura(t)
	resolver := &Resolver{
		HasuraClient: hasura,
		AuthService:  services.NewAuthService(hasura, nil, "test-jwt-secret", false),
	}

	resp, raw := doQuery(t, newTestHandler(t, resolver, false),
		`mutation { requestLoginCode(email: "user@example.com") { success message error } }`)
	if len(resp.Errors) != 0 {
		t.Fatalf("unexpected GraphQL errors: %s", raw)
	}
	assertNoUpstreamLeak(t, raw)
}

func TestHasuraHTMLError_ResolverErrorIsGeneric(t *testing.T) {
	resolver := &Resolver{HasuraClient: newFailingHasura(t)}

	resp, raw := doQuery(t, newTestHandler(t, resolver, false), `{ movie(id: "abc") { id title } }`)
	if len(resp.Errors) == 0 {
		t.Fatalf("expected a GraphQL error, got %s", raw)
	}
	assertNoUpstreamLeak(t, raw)
}

func TestClientErrorMessage_KeepsLocalErrors(t *testing.T) {
	err := fmt.Errorf("invalid or expired login code")
	if got := clientErrorMessage(context.Background(), "", err); got != err.Error() {
		t.Errorf("got %q, want %q", got, err.Error())
	}
	if got := clientErrorMessage(context.Background(), "Failed to save", err); got != "Failed to save: "+err.Error() {
		t.Errorf("got %q", got)
	}
}
