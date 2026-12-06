package graph

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
)

// newAuthLimitTestServer builds a GraphQL server with the extension. The
// resolver has no services: the operations used here either get rejected
// before execution or return early on empty input.
func newAuthLimitTestServer() *handler.Server {
	srv := handler.New(NewExecutableSchema(Config{Resolvers: &Resolver{}}))
	srv.AddTransport(transport.POST{})
	srv.Use(AuthOperationLimit{})
	return srv
}

type authLimitResponse struct {
	Data   map[string]interface{} `json:"data"`
	Errors []struct {
		Message    string                 `json:"message"`
		Extensions map[string]interface{} `json:"extensions"`
	} `json:"errors"`
}

func postQuery(t *testing.T, srv http.Handler, query string) authLimitResponse {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"query": query})
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/query", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.ServeHTTP(rr, req)

	var resp authLimitResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response %q: %v", rr.Body.String(), err)
	}
	return resp
}

func TestAuthOperationLimit(t *testing.T) {
	srv := newAuthLimitTestServer()

	tests := []struct {
		name     string
		query    string
		rejected bool
	}{
		{
			name:  "single verifyLoginCode passes",
			query: `mutation { verifyLoginCode(email: "", code: "") { success error } }`,
		},
		{
			name:  "single requestLoginCode passes",
			query: `mutation { requestLoginCode(email: "") { success error } }`,
		},
		{
			name:  "one of each passes",
			query: `mutation { requestLoginCode(email: "") { success } verifyLoginCode(email: "", code: "") { success } }`,
		},
		{
			name: "two aliased verifyLoginCode rejected",
			query: `mutation {
				a: verifyLoginCode(email: "x@example.com", code: "000001") { success }
				b: verifyLoginCode(email: "x@example.com", code: "000002") { success }
			}`,
			rejected: true,
		},
		{
			name: "two aliased requestLoginCode rejected",
			query: `mutation {
				a: requestLoginCode(email: "x@example.com") { success }
				b: requestLoginCode(email: "y@example.com") { success }
			}`,
			rejected: true,
		},
		{
			name: "duplicate via inline fragment rejected",
			query: `mutation {
				verifyLoginCode(email: "x@example.com", code: "000001") { success }
				... on Mutation { b: verifyLoginCode(email: "x@example.com", code: "000002") { success } }
			}`,
			rejected: true,
		},
		{
			name: "duplicate via fragment spreads rejected",
			query: `mutation {
				...Guess
				b: verifyLoginCode(email: "x@example.com", code: "000002") { success }
			}
			fragment Guess on Mutation { a: verifyLoginCode(email: "x@example.com", code: "000001") { success } }`,
			rejected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp := postQuery(t, srv, tt.query)

			if tt.rejected {
				if len(resp.Errors) == 0 {
					t.Fatalf("expected operation to be rejected, got data %v", resp.Data)
				}
				if code := resp.Errors[0].Extensions["code"]; code != "AUTH_OPERATION_LIMIT" {
					t.Errorf("error code = %v, want AUTH_OPERATION_LIMIT (message %q)", code, resp.Errors[0].Message)
				}
				if resp.Data != nil {
					t.Errorf("expected no data for rejected operation, got %v", resp.Data)
				}
				return
			}

			if len(resp.Errors) != 0 {
				t.Fatalf("expected operation to pass, got errors %+v", resp.Errors)
			}
		})
	}
}
