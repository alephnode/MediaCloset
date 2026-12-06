// Command server runs the MediaCloset GraphQL API.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"mediacloset/api/internal/config"
	"mediacloset/api/internal/graph"
	custommw "mediacloset/api/internal/middleware"
	"mediacloset/api/internal/ratelimit"
	"mediacloset/api/internal/services"
)

var startTime = time.Now()

// version is reported by /health and the GraphQL health query. Release builds
// set it with -ldflags "-X main.version=..." (see Dockerfile).
var version = "dev"

func main() {
	log.Println("Starting MediaCloset GraphQL API...")

	cfg := config.Load()

	r := chi.NewRouter()

	// Middleware block
	r.Use(middleware.RequestID)
	r.Use(custommw.ClientIPMiddleware) // Railway-aware client IP (replaces chi RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(requestTimeout))

	// API key authentication for clients
	r.Use(custommw.APIKeyAuth(cfg.APIKey, cfg.IsDevelopment()))

	rateLimiter := ratelimit.NewServiceLimiter()
	omdbService := services.NewOMDBService(cfg.OMDBAPIKey)
	musicBrainzService := services.NewMusicBrainzService(rateLimiter)
	discogsService := services.NewDiscogsService(cfg.DiscogsKey, cfg.DiscogsSecret)
	itunesService := services.NewITunesService()
	barcodeService := services.NewBarcodeService(
		discogsService,
		itunesService,
		musicBrainzService,
		omdbService,
	)
	hasuraClient := services.NewHasuraClient(cfg.HasuraEndpoint, cfg.HasuraAdminSecret)

	var emailService *services.EmailService
	if cfg.AWSSESFromEmail != "" && cfg.AWSAccessKeyID != "" && cfg.AWSSecretAccessKey != "" {
		var err error
		emailService, err = services.NewEmailService(
			context.Background(),
			cfg.AWSRegion,
			cfg.AWSAccessKeyID,
			cfg.AWSSecretAccessKey,
			cfg.AWSSESFromEmail,
		)
		if err != nil {
			log.Printf("Warning: Failed to initialize email service: %v", err)
			log.Println("Login codes will be logged to console instead")
		}
	} else if !cfg.IsDevelopment() {
		log.Println("Warning: AWS SES not fully configured ")
	}

	authService := services.NewAuthService(hasuraClient, emailService, cfg.JWTSecret, cfg.IsDevelopment())

	// S3 service for image uploads (optional)
	var s3Service *services.S3Service
	if cfg.S3Bucket != "" && cfg.S3URLPrefix != "" && cfg.AWSAccessKeyID != "" && cfg.AWSSecretAccessKey != "" {
		var err error
		s3Service, err = services.NewS3Service(
			context.Background(),
			cfg.AWSRegion,
			cfg.AWSAccessKeyID,
			cfg.AWSSecretAccessKey,
			cfg.S3Bucket,
			cfg.S3URLPrefix,
		)
		if err != nil {
			log.Printf("Warning: Failed to initialize S3 service: %v", err)
			log.Println("Image uploads will not be available")
		} else {
			log.Printf("S3 image upload enabled (bucket: %s)", cfg.S3Bucket)
		}
	} else if !cfg.IsDevelopment() {
		log.Println("Warning: S3 not configured, image uploads will not be available")
	}

	// JWT authentication middleware (user authentication)
	r.Use(custommw.JWTAuth(authService))

	// Rate limit per user (valid JWT) or client IP; must run after JWTAuth
	apiRateLimiter := custommw.NewRateLimiter()
	r.Use(apiRateLimiter.Middleware())

	resolver := &graph.Resolver{
		Config:          cfg,
		OMDBService:     omdbService,
		MusicBrainz:     musicBrainzService,
		Discogs:         discogsService,
		ITunes:          itunesService,
		BarcodeService:  barcodeService,
		HasuraClient:    hasuraClient,
		AuthService:     authService,
		S3Service:       s3Service,
		RateLimiter:     rateLimiter,
		ServerStartTime: startTime,
		Version:         version,
	}
	srv := graph.NewServer(graph.NewExecutableSchema(graph.Config{Resolvers: resolver}), cfg.IsDevelopment())
	srv.Use(graph.AuthOperationLimit{})

	if cfg.IsDevelopment() {
		r.Handle("/", playground.Handler("MediaCloset GraphQL", "/query"))
		log.Println("GraphQL playground available at http://localhost:" + cfg.Port + "/")
	}

	r.Handle("/query", srv)

	r.Get("/health", healthHandler(version, startTime))

	addr := cfg.GetServerAddress()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr)
	if err != nil {
		log.Fatal("Server failed to start:", err)
	}
	log.Printf("Server listening on %s", addr)
	log.Printf("GraphQL endpoint: http://localhost%s/query", addr)

	// Railway sends SIGTERM on deploy; finish in-flight requests before exiting.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, newHTTPServer(r), ln, shutdownTimeout)
	stop()
	if err != nil {
		log.Fatal("Server error:", err)
	}
	log.Println("Server stopped")
}

const (
	// requestTimeout is enforced per request by chi's Timeout middleware.
	requestTimeout = 60 * time.Second
	// shutdownTimeout bounds how long in-flight requests get to finish after
	// SIGINT/SIGTERM.
	shutdownTimeout = 30 * time.Second
)

// newHTTPServer returns an http.Server with timeouts that protect against slow
// clients. WriteTimeout is longer than requestTimeout so chi's Timeout
// middleware can still write its 504 response.
func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      requestTimeout + 15*time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Uptime  int    `json:"uptime"`
}

// healthHandler serves GET /health (used by Railway's healthcheck).
func healthHandler(version string, start time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(healthResponse{
			Status:  "ok",
			Version: version,
			Uptime:  int(time.Since(start).Seconds()),
		})
	}
}

// run serves on ln until ctx is cancelled, then shuts srv down gracefully,
// letting in-flight requests finish for up to shutdownTimeout.
func run(ctx context.Context, srv *http.Server, ln net.Listener, shutdownTimeout time.Duration) error {
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}

	log.Println("Shutting down server...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
