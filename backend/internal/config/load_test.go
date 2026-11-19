package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Verification on is the production shape, so an issuer and a client id are
// what a deployment has to provide. Starting without them would only move the
// failure into the browser.
func TestLoadRequiresTheIssuerAndTheClientID(t *testing.T) {
	t.Setenv("AUTH_DISABLED", "false")
	t.Setenv("OIDC_ISSUER", "")
	t.Setenv("OIDC_CLIENT_ID", "")

	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "OIDC_ISSUER") {
		t.Fatalf("want a missing issuer to be refused, got %v", err)
	}

	t.Setenv("OIDC_ISSUER", "https://auth.example.com")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "OIDC_CLIENT_ID") {
		t.Fatalf("want a missing client id to be refused, got %v", err)
	}
}

// Local development runs without a provider at all, which is the one case where
// the two required values are not.
func TestLoadAcceptsADisabledSetup(t *testing.T) {
	t.Setenv("AUTH_DISABLED", "true")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.OIDC.Disabled {
		t.Fatal("AUTH_DISABLED=true must reach the config")
	}
	if cfg.OIDC.DisabledSub == "" {
		t.Fatal("a disabled setup still needs a subject to impersonate")
	}
}

// A provider that issues aud for the client does not need the value repeated,
// and the SPA is handed the same value either way.
func TestLoadDefaultsTheAudienceToTheClientID(t *testing.T) {
	t.Setenv("AUTH_DISABLED", "false")
	t.Setenv("OIDC_ISSUER", "https://auth.example.com/")
	t.Setenv("OIDC_CLIENT_ID", "ddns-by-dnspod")
	t.Setenv("OIDC_AUDIENCE", "")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.OIDC.Audience != "ddns-by-dnspod" {
		t.Fatalf("audience = %q, want the client id", cfg.OIDC.Audience)
	}
	// The discovery URL is built by appending to the issuer, so a trailing
	// slash would land in the middle of it
	if cfg.OIDC.Issuer != "https://auth.example.com" {
		t.Fatalf("issuer = %q, want the trailing slash trimmed", cfg.OIDC.Issuer)
	}
}

// A configuration file that still lists its detection sources is read once, so
// an upgraded deployment keeps them instead of finding an empty pool.
func TestLoadReadsLegacyIPSources(t *testing.T) {
	t.Setenv("AUTH_DISABLED", "true")

	path := filepath.Join(t.TempDir(), "config.yml")
	content := `oidc:
  disabled: true
ipdetect:
  timeout: 30
  v4:
    - "https://v4.example.com/ip"
  v6:
    - "https://v6.example.com/ip"
  v4_json:
    - url: "https://json.example.com/ip"
      path:
        - "data"
        - "ip"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write the config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.LegacyIPSources) != 3 {
		t.Fatalf("legacy sources = %+v, want three", cfg.LegacyIPSources)
	}
	if cfg.LegacyIPSources[0].URL != "https://v4.example.com/ip" ||
		cfg.LegacyIPSources[0].Family != "v4" {
		t.Errorf("first source = %+v", cfg.LegacyIPSources[0])
	}
	if cfg.LegacyIPSources[1].Family != "v6" {
		t.Errorf("second source = %+v", cfg.LegacyIPSources[1])
	}
	if len(cfg.LegacyIPSources[2].Path) != 2 || cfg.LegacyIPSources[2].Path[1] != "ip" {
		t.Errorf("third source = %+v", cfg.LegacyIPSources[2])
	}
}
