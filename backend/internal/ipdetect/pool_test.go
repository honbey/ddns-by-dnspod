package ipdetect

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"ddns-by-dnspod/internal/model"
)

func TestValidateSourceChecksURLAndPath(t *testing.T) {
	if err := ValidateSource(" https://example.com/ip ", "data.ip"); err != nil {
		t.Fatalf("valid source was refused: %v", err)
	}
	cases := []struct {
		name string
		url  string
		path string
	}{
		{name: "empty url", url: " "},
		{name: "relative url", url: "/ip"},
		{name: "unsupported scheme", url: "ftp://example.com/ip"},
		{name: "empty path segment", url: "https://example.com/ip", path: "data..ip"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := ValidateSource(c.url, c.path); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestFillDefaultsOnlyFillsTheEmptyFamily(t *testing.T) {
	pool := PoolFromSources([]model.IPSource{
		{URL: "https://db.example.com/ip", Family: model.IPFamilyV4, Enabled: true},
	})
	defaults := []DefaultSource{
		{URL: "https://default-v4.example.com/ip", Family: "v4"},
		{URL: "https://default-v6.example.com/ip", Family: "v6"},
	}

	filled := FillDefaults(pool, defaults)
	if len(filled.V4) != 1 || filled.V4[0].URL != "https://db.example.com/ip" {
		t.Fatalf("the database source must outrank the default: %+v", filled.V4)
	}
	if len(filled.V6) != 1 || filled.V6[0].URL != "https://default-v6.example.com/ip" {
		t.Fatalf("the empty family must be filled from the defaults: %+v", filled.V6)
	}

	if !HasDefault(defaults, model.IPFamilyV6) {
		t.Fatal("HasDefault must see the v6 entry")
	}
	if HasDefault(defaults, "v9") {
		t.Fatal("HasDefault must not answer for an unknown family")
	}
}

func TestPoolFromSourcesUsesEnabledRowsOnly(t *testing.T) {
	sources := []model.IPSource{
		{Name: "v4 plain", URL: "https://v4.example.com/ip", Family: model.IPFamilyV4, Enabled: true},
		{Name: "v4 off", URL: "https://off.example.com/ip", Family: model.IPFamilyV4, Enabled: false},
		{Name: "v6 json", URL: "https://v6.example.com/ip", Family: model.IPFamilyV6, Path: "data.ip", Enabled: true},
	}
	got := PoolFromSources(sources)
	if len(got.V4) != 1 || len(got.V6) != 1 {
		t.Fatalf("disabled source was kept or enabled one dropped: %+v", got)
	}
	if got.V4[0].URL != "https://v4.example.com/ip" {
		t.Fatalf("wrong v4 source: %+v", got.V4[0])
	}
	if len(got.V6[0].Path) != 2 || got.V6[0].Path[0] != "data" || got.V6[0].Path[1] != "ip" {
		t.Fatalf("dotted path was not split: %+v", got.V6[0])
	}
}

func TestSetPoolSwapsSourcesForLaterRuns(t *testing.T) {
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "1.1.1.1")
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "2.2.2.2")
	}))
	defer second.Close()

	d := New([]string{first.URL}, nil, 5)
	d.SetPool(Pool{V4: []Endpoint{{URL: second.URL}}})

	got, err := d.Detect(context.Background(), V4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "2.2.2.2" {
		t.Fatalf("got %q, want the source installed by SetPool", got)
	}
}

// The pool handed out must not alias the detector's copy: a caller editing the
// answer would otherwise change the sources a later run walks.
func TestPoolReturnsACopy(t *testing.T) {
	d := NewFromPool(Pool{V4: []Endpoint{{URL: "https://example.com/ip", Path: []string{"ip"}}}}, 5)
	got := d.Pool()
	got.V4[0].URL = "https://changed.example.com/ip"
	got.V4[0].Path[0] = "changed"

	current := d.Pool()
	if current.V4[0].URL != "https://example.com/ip" || current.V4[0].Path[0] != "ip" {
		t.Fatal("editing the returned pool changed the detector")
	}
}

// A JSON source listed with a path is parsed even when it precedes a plain one,
// which is what an order set in the settings page means.
func TestDetectKeepsPoolOrder(t *testing.T) {
	jsonSource := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"ip":"3.3.3.3"}`)
	}))
	defer jsonSource.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "4.4.4.4")
	}))
	defer plain.Close()

	d := NewFromPool(Pool{V4: []Endpoint{
		{URL: jsonSource.URL, Path: []string{"ip"}},
		{URL: plain.URL},
	}}, 5)

	got, err := d.Detect(context.Background(), V4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "3.3.3.3" {
		t.Fatalf("got %q, want the first source in the pool", got)
	}
}

// NewWithJSON keeps the configuration's rule that a plain source outranks a
// JSON one, regardless of which list is handed to the constructor first.
func TestNewWithJSONKeepsPlainSourcesFirst(t *testing.T) {
	jsonSource := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"ip":"5.5.5.5"}`)
	}))
	defer jsonSource.Close()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "6.6.6.6")
	}))
	defer plain.Close()

	d := NewWithJSON([]string{plain.URL}, nil, []Endpoint{{URL: jsonSource.URL, Path: []string{"ip"}}}, nil, 5)

	got, err := d.Detect(context.Background(), V4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "6.6.6.6" {
		t.Fatalf("got %q, want the plain source", got)
	}
}
