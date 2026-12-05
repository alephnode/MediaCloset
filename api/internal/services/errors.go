package services

import (
	"errors"
	"fmt"
)

// ErrUpstream marks errors caused by an upstream dependency (Hasura, OMDB,
// Discogs, MusicBrainz, iTunes, AWS) failing or being unreachable. Their
// messages can contain upstream response bodies, hostnames, or query details,
// so they must be logged server-side and never returned to clients verbatim.
// Check with errors.Is(err, ErrUpstream).
var ErrUpstream = errors.New("upstream service error")

// maxUpstreamBodyLog caps how much of an upstream response body is kept for logs.
const maxUpstreamBodyLog = 2048

// UpstreamError describes a failed call to an upstream service. Error()
// includes full detail for server-side logs; it is not safe to show to clients.
type UpstreamError struct {
	Service    string // e.g. "hasura", "omdb"
	StatusCode int    // HTTP status, or 0 if no response was received
	Body       string // response body (truncated), if any
	Err        error  // underlying cause, if any
}

func (e *UpstreamError) Error() string {
	msg := e.Service + ": "
	switch {
	case e.StatusCode != 0 && e.Body != "":
		msg += fmt.Sprintf("unexpected status code: %d, body: %s", e.StatusCode, e.Body)
	case e.StatusCode != 0:
		msg += fmt.Sprintf("unexpected status code: %d", e.StatusCode)
	case e.Err != nil:
		msg += e.Err.Error()
	default:
		msg += "request failed"
	}
	return msg
}

func (e *UpstreamError) Unwrap() error { return e.Err }

// Is reports true for ErrUpstream so callers can classify without errors.As.
func (e *UpstreamError) Is(target error) bool { return target == ErrUpstream }

// upstreamStatusError builds an UpstreamError for a non-2xx HTTP response.
func upstreamStatusError(service string, statusCode int, body []byte) error {
	b := string(body)
	if len(b) > maxUpstreamBodyLog {
		b = b[:maxUpstreamBodyLog] + "...(truncated)"
	}
	return &UpstreamError{Service: service, StatusCode: statusCode, Body: b}
}

// upstreamError wraps a transport/parse/protocol failure from an upstream service.
func upstreamError(service string, err error) error {
	return &UpstreamError{Service: service, Err: err}
}
