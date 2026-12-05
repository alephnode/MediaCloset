package graph

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

// singleUseAuthFields are root fields that may appear at most once per
// operation. Without this, aliases could bundle many login code guesses (or
// code requests) into one HTTP request, bypassing per-request rate limits.
var singleUseAuthFields = map[string]bool{
	"requestLoginCode": true,
	"verifyLoginCode":  true,
}

// AuthOperationLimit is a gqlgen handler extension that rejects operations
// selecting requestLoginCode or verifyLoginCode more than once, including
// via aliases and fragments.
type AuthOperationLimit struct{}

var (
	_ graphql.HandlerExtension        = AuthOperationLimit{}
	_ graphql.OperationContextMutator = AuthOperationLimit{}
)

// ExtensionName implements graphql.HandlerExtension.
func (AuthOperationLimit) ExtensionName() string { return "AuthOperationLimit" }

// Validate implements graphql.HandlerExtension.
func (AuthOperationLimit) Validate(graphql.ExecutableSchema) error { return nil }

// MutateOperationContext implements graphql.OperationContextMutator. It runs
// after parsing and validation, before any resolver.
func (AuthOperationLimit) MutateOperationContext(_ context.Context, opCtx *graphql.OperationContext) *gqlerror.Error {
	if opCtx.Operation == nil {
		return nil
	}

	counts := make(map[string]int)
	countRootFields(opCtx.Operation.SelectionSet, opCtx.Doc, counts)

	for name, n := range counts {
		if n > 1 {
			err := gqlerror.Errorf("%s may only be selected once per operation", name)
			err.Extensions = map[string]interface{}{"code": "AUTH_OPERATION_LIMIT"}
			return err
		}
	}
	return nil
}

// countRootFields counts single-use auth fields selected at the root of an
// operation, following inline fragments and fragment spreads. Fragment cycles
// are rejected during validation, before this runs.
func countRootFields(set ast.SelectionSet, doc *ast.QueryDocument, counts map[string]int) {
	for _, sel := range set {
		switch s := sel.(type) {
		case *ast.Field:
			if singleUseAuthFields[s.Name] {
				counts[s.Name]++
			}
		case *ast.InlineFragment:
			countRootFields(s.SelectionSet, doc, counts)
		case *ast.FragmentSpread:
			def := s.Definition
			if def == nil && doc != nil {
				def = doc.Fragments.ForName(s.Name)
			}
			if def == nil {
				continue
			}
			countRootFields(def.SelectionSet, doc, counts)
		}
	}
}
