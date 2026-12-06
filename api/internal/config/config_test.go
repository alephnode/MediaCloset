package config

import (
	"os"
	"strings"
	"testing"
)

// setRequired sets every required variable so parse only fails on what a
// test is checking. Values are dummies; nothing external is contacted.
func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("API_KEY", "test-api-key")
	t.Setenv("OMDB_API_KEY", "test-omdb-key")
	t.Setenv("HASURA_ENDPOINT", "http://hasura.invalid/v1/graphql")
	t.Setenv("HASURA_ADMIN_SECRET", "test-hasura-secret")
	t.Setenv("JWT_SECRET", "test-jwt-secret")
}

// unsetEnv removes key for the duration of the test and restores it after.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "") // registers restore of the original value
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
}

func TestParseEnvironment(t *testing.T) {
	tests := []struct {
		name    string
		unset   bool
		value   string
		want    string
		wantDev bool
		wantErr bool
	}{
		{name: "unset defaults to production", unset: true, want: EnvProduction},
		{name: "empty defaults to production", value: "", want: EnvProduction},
		{name: "development", value: "development", want: EnvDevelopment, wantDev: true},
		{name: "production", value: "production", want: EnvProduction},
		{name: "invalid value", value: "staging", wantErr: true},
		{name: "typo", value: "developement", wantErr: true}, //nolint:misspell // deliberate typo under test
		{name: "wrong case", value: "Development", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequired(t)
			if tt.unset {
				unsetEnv(t, "ENVIRONMENT")
			} else {
				t.Setenv("ENVIRONMENT", tt.value)
			}

			cfg, err := parse(newViper())
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got config with environment %q", cfg.Environment)
				}
				if !strings.Contains(err.Error(), "ENVIRONMENT") {
					t.Errorf("error should mention ENVIRONMENT, got %q", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Environment != tt.want {
				t.Errorf("Environment = %q, want %q", cfg.Environment, tt.want)
			}
			if cfg.IsDevelopment() != tt.wantDev {
				t.Errorf("IsDevelopment() = %v, want %v", cfg.IsDevelopment(), tt.wantDev)
			}
		})
	}
}

func TestParseRequiresVariables(t *testing.T) {
	for _, name := range []string{"API_KEY", "OMDB_API_KEY", "HASURA_ENDPOINT", "HASURA_ADMIN_SECRET", "JWT_SECRET"} {
		t.Run(name, func(t *testing.T) {
			setRequired(t)
			t.Setenv("ENVIRONMENT", "production")
			unsetEnv(t, name)

			_, err := parse(newViper())
			if err == nil {
				t.Fatalf("expected error when %s is unset", name)
			}
			if !strings.Contains(err.Error(), name) {
				t.Errorf("error should mention %s, got %q", name, err)
			}
		})
	}
}

func TestParseMinimumIOSVersion(t *testing.T) {
	tests := []struct {
		name    string
		unset   bool
		value   string
		want    string
		wantErr bool
	}{
		{name: "unset defaults to 1.0.0", unset: true, want: "1.0.0"},
		{name: "empty defaults to 1.0.0", value: "", want: "1.0.0"},
		{name: "major only", value: "2", want: "2"},
		{name: "major and minor", value: "1.2", want: "1.2"},
		{name: "major, minor and patch", value: "1.2.3", want: "1.2.3"},
		{name: "multi-digit parts", value: "10.20.30", want: "10.20.30"},
		{name: "zeros", value: "0.0.0", want: "0.0.0"},
		{name: "letter in a part", value: "1.x.5", wantErr: true},
		{name: "too many parts", value: "1.2.3.4", wantErr: true},
		{name: "prerelease suffix", value: "1.0.0-beta", wantErr: true},
		{name: "leading v", value: "v1.0.0", wantErr: true},
		{name: "trailing dot", value: "1.0.", wantErr: true},
		{name: "empty part", value: "1..0", wantErr: true},
		{name: "negative part", value: "1.-1.0", wantErr: true},
		{name: "surrounding whitespace", value: " 1.0.0 ", wantErr: true},
		{name: "trailing newline", value: "1.0.0\n", wantErr: true},
		{name: "not a version", value: "latest", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequired(t)
			t.Setenv("ENVIRONMENT", "production")
			if tt.unset {
				unsetEnv(t, "MINIMUM_IOS_VERSION")
			} else {
				t.Setenv("MINIMUM_IOS_VERSION", tt.value)
			}

			cfg, err := parse(newViper())
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got config with MinimumIOSVersion %q", cfg.MinimumIOSVersion)
				}
				if !strings.Contains(err.Error(), "MINIMUM_IOS_VERSION") {
					t.Errorf("error should mention MINIMUM_IOS_VERSION, got %q", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.MinimumIOSVersion != tt.want {
				t.Errorf("MinimumIOSVersion = %q, want %q", cfg.MinimumIOSVersion, tt.want)
			}
		})
	}
}
