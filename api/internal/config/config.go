// Package config loads server configuration from the environment and .env files.
package config

import (
	"errors"
	"fmt"
	"log"
	"regexp"

	"github.com/spf13/viper"
)

// Config holds the server settings read at startup.
type Config struct {
	Port        string
	Environment string

	HasuraEndpoint    string
	HasuraAdminSecret string

	APIKey        string // API key for client authentication (legacy, can be removed later)
	OMDBAPIKey    string
	DiscogsKey    string
	DiscogsSecret string
	LastFMAPIKey  string

	// Auth
	JWTSecret string // Secret key for JWT token signing

	// AWS SES Email
	AWSRegion          string
	AWSAccessKeyID     string
	AWSSecretAccessKey string
	AWSSESFromEmail    string // Verified sender email in SES

	// AWS S3 Image Uploads
	S3Bucket    string
	S3URLPrefix string // Public URL base, e.g. https://bucket.s3.amazonaws.com

	// Feature flags
	EnableCache     bool
	EnableRateLimit bool

	// App version gating (forced updates)
	MinimumIOSVersion  string
	ForceUpdateMessage string
	AppStoreURL        string
}

// Valid values for ENVIRONMENT.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// iosVersionPattern matches 1 to 3 dot-separated non-negative integers, such
// as "1", "1.2" or "1.2.3". The iOS app compares versions numerically and
// ignores parts it cannot parse, so anything else could force or skip updates.
var iosVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,2}$`)

// Load reads configuration from the environment and an optional .env file.
// It exits the process if the configuration is invalid.
func Load() *Config {
	v := newViper()

	// Read config file (optional - env vars take precedence)
	v.SetConfigName(".env")
	v.SetConfigType("env")
	v.AddConfigPath(".")
	v.AddConfigPath("..")
	v.AddConfigPath("../..")
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if errors.As(err, &notFound) {
			log.Println("No .env file found, using environment variables")
		} else {
			log.Printf("Error reading config file: %v", err)
		}
	}

	cfg, err := parse(v)
	if err != nil {
		log.Fatalf("Invalid configuration: %v", err)
	}

	log.Printf("Config loaded: environment=%s, port=%s", cfg.Environment, cfg.Port)
	return cfg
}

// newViper returns a viper instance that reads environment variables and has
// all defaults applied. It does not read any config file.
func newViper() *viper.Viper {
	v := viper.New()
	v.AutomaticEnv()

	v.SetDefault("PORT", "8080")
	// Fail safe: a missing ENVIRONMENT must never enable development mode.
	v.SetDefault("ENVIRONMENT", EnvProduction)
	v.SetDefault("ENABLE_CACHE", false)
	v.SetDefault("ENABLE_RATE_LIMIT", true)
	v.SetDefault("AWS_REGION", "us-east-1")

	// App version gating defaults
	v.SetDefault("MINIMUM_IOS_VERSION", "1.0.0")
	v.SetDefault("FORCE_UPDATE_MESSAGE", "Please update to the latest version to continue using MediaCloset.")
	v.SetDefault("APP_STORE_URL", "")

	return v
}

// parse builds a Config from v and validates it.
func parse(v *viper.Viper) (*Config, error) {
	cfg := &Config{
		Port:               v.GetString("PORT"),
		Environment:        v.GetString("ENVIRONMENT"),
		HasuraEndpoint:     v.GetString("HASURA_ENDPOINT"),
		HasuraAdminSecret:  v.GetString("HASURA_ADMIN_SECRET"),
		APIKey:             v.GetString("API_KEY"),
		OMDBAPIKey:         v.GetString("OMDB_API_KEY"),
		DiscogsKey:         v.GetString("DISCOGS_CONSUMER_KEY"),
		DiscogsSecret:      v.GetString("DISCOGS_CONSUMER_SECRET"),
		LastFMAPIKey:       v.GetString("LASTFM_API_KEY"),
		JWTSecret:          v.GetString("JWT_SECRET"),
		AWSRegion:          v.GetString("AWS_REGION"),
		AWSAccessKeyID:     v.GetString("AWS_ACCESS_KEY_ID"),
		AWSSecretAccessKey: v.GetString("AWS_SECRET_ACCESS_KEY"),
		AWSSESFromEmail:    v.GetString("AWS_SES_FROM_EMAIL"),
		S3Bucket:           v.GetString("S3_BUCKET"),
		S3URLPrefix:        v.GetString("S3_URL_PREFIX"),
		EnableCache:        v.GetBool("ENABLE_CACHE"),
		EnableRateLimit:    v.GetBool("ENABLE_RATE_LIMIT"),

		MinimumIOSVersion:  v.GetString("MINIMUM_IOS_VERSION"),
		ForceUpdateMessage: v.GetString("FORCE_UPDATE_MESSAGE"),
		AppStoreURL:        v.GetString("APP_STORE_URL"),
	}

	switch cfg.Environment {
	case EnvDevelopment, EnvProduction:
	default:
		return nil, fmt.Errorf("ENVIRONMENT must be %q or %q, got %q", EnvDevelopment, EnvProduction, cfg.Environment)
	}

	required := []struct {
		name  string
		value string
	}{
		{"API_KEY", cfg.APIKey},
		{"OMDB_API_KEY", cfg.OMDBAPIKey},
		{"HASURA_ENDPOINT", cfg.HasuraEndpoint},
		{"HASURA_ADMIN_SECRET", cfg.HasuraAdminSecret},
		{"JWT_SECRET", cfg.JWTSecret},
	}
	for _, r := range required {
		if r.value == "" {
			return nil, fmt.Errorf("%s is required", r.name)
		}
	}

	if !iosVersionPattern.MatchString(cfg.MinimumIOSVersion) {
		return nil, fmt.Errorf("MINIMUM_IOS_VERSION must be 1 to 3 dot-separated numbers such as 1.0.0, got %q", cfg.MinimumIOSVersion)
	}

	return cfg, nil
}

// IsDevelopment reports whether the server runs in the development environment.
func (c *Config) IsDevelopment() bool {
	return c.Environment == EnvDevelopment
}

// GetServerAddress returns the listen address for the configured port.
func (c *Config) GetServerAddress() string {
	return fmt.Sprintf(":%s", c.Port)
}
