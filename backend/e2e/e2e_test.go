//go:build e2e

// Package e2e drives the built server against a temporary database.
// Build the frontend first so the binary has assets to embed:
//
//	GOPATH=~/.go go test -tags=e2e ./e2e/ -v
package e2e

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestProbesAndEmbeddedSPA(t *testing.T) {
	srv := startServer(t, serverOptions{})
	a := &api{t: t, base: srv.base, hc: &http.Client{Timeout: 15 * time.Second}}

	t.Run("serves the bundle and falls back to it", func(t *testing.T) {
		code, index := a.do(http.MethodGet, "/", nil)
		if code != http.StatusOK || !contains(index, `id="root"`) {
			t.Fatalf("GET / = %d, body %s", code, index)
		}
		// A client-side route is not a file; it must still answer with the app.
		if code, spa := a.do(http.MethodGet, "/accounts", nil); code != http.StatusOK || !contains(spa, `id="root"`) {
			t.Fatalf("GET /accounts = %d", code)
		}
		asset := regexp.MustCompile(`/assets/[^"]+\.js`).FindString(string(index))
		if asset == "" {
			t.Fatal("index has no JS asset reference")
		}
		if code, _ := a.do(http.MethodGet, asset, nil); code != http.StatusOK {
			t.Fatalf("GET %s = %d", asset, code)
		}
	})

	t.Run("answers both probes", func(t *testing.T) {
		code, raw := a.do(http.MethodGet, "/api/health", nil)
		if code != http.StatusOK {
			t.Fatalf("health = %d, body %s", code, raw)
		}
		var health struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		decodeEnvelope(t, raw, &health)
		if health.Status != "ok" {
			t.Errorf("health status = %q", health.Status)
		}
		if health.Version == "" {
			t.Error("health carries no version")
		}

		if code, raw := a.do(http.MethodGet, "/api/ready", nil); code != http.StatusOK {
			t.Fatalf("ready = %d, body %s", code, raw)
		}
	})

	t.Run("describes itself to the client", func(t *testing.T) {
		code, raw := a.do(http.MethodGet, "/config.json", nil)
		if code != http.StatusOK {
			t.Fatalf("config.json = %d", code)
		}
		var cfg struct {
			AppName      string `json:"appName"`
			AuthRequired bool   `json:"authRequired"`
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatalf("decode config.json: %v (%s)", err, raw)
		}
		if cfg.AppName == "" {
			t.Error("config.json names no app")
		}
		// Verification is off for this instance, which is what the SPA uses to
		// decide whether to send the visitor to the IdP.
		if cfg.AuthRequired {
			t.Error("authRequired is true while verification is off")
		}
	})

	t.Run("unknown API paths are JSON, not the page", func(t *testing.T) {
		code, raw := a.do(http.MethodGet, "/api/does-not-exist", nil)
		if code != http.StatusNotFound {
			t.Fatalf("unknown API path = %d, body %s", code, raw)
		}
		var payload struct {
			Error     string `json:"error"`
			RequestID string `json:"request_id"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("unknown API path answered HTML: %s", raw)
		}
		if payload.Error == "" {
			t.Error("the JSON 404 names no error")
		}
	})

	t.Run("metrics are off by default", func(t *testing.T) {
		code, raw := a.do(http.MethodGet, "/metrics", nil)
		if code != http.StatusNotFound {
			t.Fatalf("/metrics = %d, body %s", code, raw)
		}
		if err := json.Unmarshal(raw, &struct{}{}); err != nil {
			t.Fatalf("/metrics answered something other than JSON: %s", raw)
		}
	})
}

// The answer stops being 401 once the per-source budget is spent.
func TestRejectionBudget(t *testing.T) {
	srv := startServer(t, serverOptions{auth: true})
	a := &api{t: t, base: srv.base, hc: &http.Client{Timeout: 15 * time.Second}}

	badToken := map[string]string{"Authorization": "Bearer not-a-real-token"}

	if code, _ := a.do(http.MethodGet, "/api/accounts", badToken); code != http.StatusUnauthorized {
		t.Fatalf("first bad token = %d, want 401", code)
	}

	// The budget is per source per minute; 127.0.0.1 is the only source here.
	var code int
	for i := 0; i < 60; i++ {
		code, _ = a.do(http.MethodGet, "/api/accounts", badToken)
		if code == http.StatusTooManyRequests {
			break
		}
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("after 60 rejected tokens the answer is still %d, want 429", code)
	}

	// A 429 is deliberately not given a request id: the point is to stop
	// spending work on the caller, and an id is work.
	_, raw := a.do(http.MethodGet, "/api/accounts", badToken)
	var payload struct {
		Error     string `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("429 is not JSON: %s", raw)
	}
	if payload.Error == "" {
		t.Error("429 names no error")
	}
	if payload.RequestID != "" {
		t.Errorf("429 carries a request id %q, want none", payload.RequestID)
	}

	// The health probe stays public and unthrottled: an orchestrator must not
	// lose the ability to restart a process that is being flooded.
	if code, _ := a.do(http.MethodGet, "/api/health", nil); code != http.StatusOK {
		t.Errorf("health during a flood = %d, want 200", code)
	}
}

// The container healthcheck runs this command with the server's own config.
func TestHealthcheckCommand(t *testing.T) {
	srv := startServer(t, serverOptions{})

	// DDNS_* wins over the file in viper; keep the server's environment.
	up := exec.Command(srv.bin, "-healthcheck", "-c", srv.cfg)
	up.Env = envWithoutDDNS()
	if out, err := up.CombinedOutput(); err != nil {
		t.Fatalf("healthcheck against a running server = %v\n%s", err, out)
	}

	dead := freeAddr(t)
	down := exec.Command(srv.bin, "-healthcheck", "-healthcheck-url", "http://"+dead+"/api/health")
	down.Env = envWithoutDDNS()
	out, err := down.CombinedOutput()
	if err == nil {
		t.Fatalf("healthcheck against %s must fail, output:\n%s", dead, out)
	}
}

// localIssuer is a one-key OIDC provider, so a Bearer success path can be
// exercised without a real identity provider.
type localIssuer struct {
	server   *httptest.Server
	key      *rsa.PrivateKey
	clientID string
	kid      string
}

func newLocalIssuer(t *testing.T) *localIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	i := &localIssuer{key: key, clientID: "e2e", kid: "e2e-key"}
	mux := http.NewServeMux()
	i.server = httptest.NewServer(mux)
	t.Cleanup(i.server.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":            i.server.URL,
			"jwks_uri":          i.server.URL + "/jwks",
			"userinfo_endpoint": i.server.URL + "/userinfo",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		e := big.NewInt(int64(i.key.PublicKey.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA",
				"kid": i.kid,
				"n":   base64.RawURLEncoding.EncodeToString(i.key.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(e),
			}},
		})
	})
	return i
}

func (i *localIssuer) token(t *testing.T) string {
	t.Helper()
	claims := jwt.MapClaims{
		"iss":                i.server.URL,
		"aud":                i.clientID,
		"sub":                "e2e-user",
		"preferred_username": "e2e",
		"groups":             []string{"admins"},
		"exp":                time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = i.kid
	signed, err := token.SignedString(i.key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

// A valid access token must open the normal /api routes, not just be refused
// less loudly than a bad one.
func TestBearerSuccessPath(t *testing.T) {
	issuer := newLocalIssuer(t)
	srv := startServer(t, serverOptions{
		auth:     true,
		issuer:   issuer.server.URL,
		clientID: issuer.clientID,
	})
	a := &api{t: t, base: srv.base, hc: &http.Client{Timeout: 15 * time.Second}}

	code, raw := a.do(http.MethodGet, "/api/accounts", map[string]string{
		"Authorization": "Bearer " + issuer.token(t),
	})
	if code != http.StatusOK {
		t.Fatalf("valid Bearer token = %d, want 200 (%s)", code, raw)
	}
}

// API keys are the other real auth path: mint one through the UI API, then use
// it on the public API under /api/v1.
func TestAPIKeyFlow(t *testing.T) {
	srv := startServer(t, serverOptions{api: true})
	a := &api{t: t, base: srv.base, hc: &http.Client{Timeout: 15 * time.Second}}

	accountBody := []byte(`{"name":"e2e","secret_id":"id","secret_key":"secret","is_default":true}`)
	code, raw := a.doBody(http.MethodPost, "/api/accounts", nil, accountBody)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create account = %d, want 201 (%s)", code, raw)
	}
	var account struct {
		ID uint `json:"id"`
	}
	decodeEnvelope(t, raw, &account)
	if account.ID == 0 {
		t.Fatalf("created account has no id: %s", raw)
	}

	keyBody := []byte(fmt.Sprintf(`{"name":"e2e","domain":"*","account_id":%d}`, account.ID))
	code, raw = a.doBody(http.MethodPost, "/api/keys", nil, keyBody)
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("create key = %d, want 201 (%s)", code, raw)
	}
	var created struct {
		Key string `json:"key"`
	}
	decodeEnvelope(t, raw, &created)
	if created.Key == "" {
		t.Fatalf("created key has no plaintext: %s", raw)
	}

	code, raw = a.do(http.MethodGet, "/api/v1/domains/example.com/records", map[string]string{
		"X-Api-Key": created.Key,
	})
	// The seeded account has no reachable DNSPod credentials, so a provider
	// error (502) is fine. A 503 would mean the public API is switched off -
	// the endpoint then answers before the key is ever checked - and a 404 or
	// 500 means the route or handler is broken, so anything else fails.
	if code != http.StatusOK && code != http.StatusBadGateway {
		t.Fatalf("API key was not accepted: status %d (%s)", code, raw)
	}
	if code == http.StatusBadGateway {
		var payload struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("502 is not JSON: %s", raw)
		}
		if payload.Error != "DNSPod call failed" {
			t.Fatalf("502 names %q, want the provider failure wording", payload.Error)
		}
	}
}

// A guessed key costs a hash lookup. Past the same per-source budget the Bearer
// path uses, the answer must be 429 before that lookup happens.
func TestAPIKeyRejectBudget(t *testing.T) {
	srv := startServer(t, serverOptions{api: true, rejectBudget: 2})
	a := &api{t: t, base: srv.base, hc: &http.Client{Timeout: 15 * time.Second}}

	for attempt := 1; attempt <= 2; attempt++ {
		code, raw := a.do(http.MethodGet, "/api/v1/domains/example.com/records", map[string]string{
			"X-Api-Key": "ddp_not-a-real-key",
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: want 401 inside the budget, got %d (%s)", attempt, code, raw)
		}
	}

	code, raw := a.do(http.MethodGet, "/api/v1/domains/example.com/records", map[string]string{
		"X-Api-Key": "ddp_not-a-real-key",
	})
	if code != http.StatusTooManyRequests {
		t.Fatalf("want 429 past the budget, got %d (%s)", code, raw)
	}
	var payload struct {
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("429 is not JSON: %s", raw)
	}
	if payload.RequestID != "" {
		t.Errorf("429 carries a request id %q, want none", payload.RequestID)
	}
}
