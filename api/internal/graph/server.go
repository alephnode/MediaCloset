package graph

import (
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/ast"
)

// ComplexityLimit caps the cost of a single operation (gqlgen's default cost
// model: 1 per field plus its children). The iOS app's largest operation,
// GetUserAlbumsPaginated, costs 16; 100 leaves ~6x headroom while rejecting
// alias-amplified queries.
const ComplexityLimit = 100

// NewServer builds the GraphQL handler. It mirrors handler.NewDefaultServer
// except that it omits the websocket and multipart transports (the schema has
// no subscriptions or uploads), only enables introspection in development, adds
// a complexity limit, and sanitizes upstream errors.
func NewServer(es graphql.ExecutableSchema, isDevelopment bool) *handler.Server {
	srv := handler.New(es)

	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})

	srv.SetQueryCache(lru.New[*ast.QueryDocument](1000))
	srv.SetErrorPresenter(ErrorPresenter)

	if isDevelopment {
		srv.Use(extension.Introspection{})
	}
	srv.Use(extension.AutomaticPersistedQuery{
		Cache: lru.New[string](100),
	})
	srv.Use(extension.FixedComplexityLimit(ComplexityLimit))

	return srv
}
