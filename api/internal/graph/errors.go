package graph

import (
	"context"
	"errors"
	"log"

	"github.com/99designs/gqlgen/graphql"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"mediacloset/api/internal/services"
)

// GenericErrorMessage is what clients see when an upstream dependency fails.
// The full error is logged server-side with the request ID.
const GenericErrorMessage = "Service temporarily unavailable, please try again"

// clientErrorMessage returns a message that is safe to send to clients.
// Upstream errors (see services.ErrUpstream) are logged in full and replaced
// with GenericErrorMessage. Other errors are local, user-meaningful messages
// (for example "invalid or expired login code") and are kept, prefixed with
// prefix when it is non-empty.
func clientErrorMessage(ctx context.Context, prefix string, err error) string {
	if errors.Is(err, services.ErrUpstream) {
		logUpstreamError(ctx, prefix, err)
		return GenericErrorMessage
	}
	if prefix == "" {
		return err.Error()
	}
	return prefix + ": " + err.Error()
}

// clientError is clientErrorMessage for the optional `error` field of
// mutation payloads.
func clientError(ctx context.Context, prefix string, err error) *string {
	msg := clientErrorMessage(ctx, prefix, err)
	return &msg
}

// ErrorPresenter sanitizes errors returned from resolvers before gqlgen puts
// them in the GraphQL `errors[].message` field.
func ErrorPresenter(ctx context.Context, err error) *gqlerror.Error {
	if errors.Is(err, services.ErrUpstream) {
		logUpstreamError(ctx, "resolver error", err)
		return &gqlerror.Error{
			Message: GenericErrorMessage,
			Path:    graphql.GetPath(ctx),
		}
	}
	return graphql.DefaultErrorPresenter(ctx, err)
}

func logUpstreamError(ctx context.Context, op string, err error) {
	reqID := middleware.GetReqID(ctx)
	if reqID == "" {
		reqID = "-"
	}
	if op == "" {
		op = "upstream error"
	}
	log.Printf("[%s] %s: %v", reqID, op, err)
}
