// Package graph implements the GraphQL schema resolvers and server setup.
package graph

import (
	"mediacloset/api/internal/config"
	"mediacloset/api/internal/ratelimit"
	"mediacloset/api/internal/services"
	"time"
)

// This file will not be regenerated automatically.
//
// It serves as dependency injection for your app, add any dependencies you require
// here.

// Resolver holds the dependencies shared by all GraphQL resolvers.
type Resolver struct {
	Config          *config.Config
	OMDBService     *services.OMDBService
	MusicBrainz     *services.MusicBrainzService
	Discogs         *services.DiscogsService
	ITunes          *services.ITunesService
	BarcodeService  *services.BarcodeService
	HasuraClient    *services.HasuraClient
	AuthService     *services.AuthService
	S3Service       *services.S3Service
	RateLimiter     *ratelimit.ServiceLimiter
	ServerStartTime time.Time
	Version         string // build version, set via -ldflags in cmd/server
}
