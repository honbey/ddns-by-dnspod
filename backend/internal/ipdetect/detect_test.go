package ipdetect

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestExtractJSONPath(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		path []string
		want string
	}{
		{
			name: "top-level ip with default path",
			raw:  `{"ip":"1.2.3.4","city":"X"}`,
			path: nil,
			want: "1.2.3.4",
		},
		{
			name: "explicit top-level path",
			raw:  `{"ip":"1.2.3.4"}`,
			path: []string{"ip"},
			want: "1.2.3.4",
		},
		{
			name: "nested path",
			raw:  `{"data":{"ip":"1.2.3.4"}}`,
			path: []string{"data", "ip"},
			want: "1.2.3.4",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := extractJSONPath(c.raw, c.path)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestExtractJSONPathErrors(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		path []string
	}{
		{name: "invalid json", raw: "not-json", path: []string{"ip"}},
		{name: "missing key", raw: `{"other":"x"}`, path: []string{"ip"}},
		{name: "wrong type", raw: `{"ip":123}`, path: []string{"ip"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := extractJSONPath(c.raw, c.path); err == nil {
				t.Fatalf("expected error for %s", c.name)
			}
		})
	}
}

// Sources are tried one at a time, so a healthy first source costs exactly one
// request and the rest of the pool is never asked.
func TestDetectStopsAtFirstWorkingSource(t *testing.T) {
	var secondHits int32

	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "1.2.3.4")
	}))
	defer first.Close()

	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&secondHits, 1)
		fmt.Fprint(w, "5.5.5.5")
	}))
	defer second.Close()

	d := New([]string{first.URL, second.URL}, nil, 5)
	got, err := d.Detect(context.Background(), V4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "1.2.3.4" {
		t.Fatalf("got %q, want the answer of the first source", got)
	}
	if n := atomic.LoadInt32(&secondHits); n != 0 {
		t.Fatalf("second source was called %d time(s), want 0", n)
	}
}

// A source that cannot be reached must not end the run: the next one is tried.
func TestDetectFallsThroughToNextSource(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "1.2.3.4")
	}))
	defer good.Close()

	// Port 1 is refused straight away, so this exercises the fallback path
	// without waiting for a timeout.
	d := New([]string{"http://127.0.0.1:1", good.URL}, nil, 5)
	got, err := d.Detect(context.Background(), V4)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "1.2.3.4" {
		t.Fatalf("got %q, want the answer of the surviving source", got)
	}
}

func TestDetectReportsWhenEverySourceFails(t *testing.T) {
	d := New([]string{"http://127.0.0.1:1"}, nil, 5)
	if _, err := d.Detect(context.Background(), V4); err == nil {
		t.Fatal("want an error when no source answers")
	}
}

// Concurrent callers for one family share a single walk of the pool: Run All
// fires several task runs at once, and they all want the same address.
func TestConcurrentDetectSharesOneWalk(t *testing.T) {
	var hits int32
	started := make(chan struct{})
	release := make(chan struct{})

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// Only the walk that starts first is held; a second walk would answer
		// at once and with a different address, which the assertions catch.
		if atomic.AddInt32(&hits, 1) == 1 {
			close(started)
			<-release
			fmt.Fprint(w, "1.2.3.4")
			return
		}
		fmt.Fprint(w, "9.9.9.9")
	}))
	defer source.Close()

	d := New([]string{source.URL}, nil, 5)

	results := make(chan string, 2)
	call := func() {
		ip, err := d.Detect(context.Background(), V4)
		if err != nil {
			results <- "err: " + err.Error()
			return
		}
		results <- ip
	}
	go call()
	<-started
	go call()
	// Time for the second caller to reach the walk in progress before it ends.
	time.Sleep(50 * time.Millisecond)
	close(release)

	for i := 0; i < 2; i++ {
		if got := <-results; got != "1.2.3.4" {
			t.Fatalf("caller %d got %q, want the shared answer", i+1, got)
		}
	}
	if n := atomic.LoadInt32(&hits); n != 1 {
		t.Fatalf("the source was hit %d time(s), want one shared walk", n)
	}
}

func TestValidateFamily(t *testing.T) {
	d := &Detector{}
	cases := []struct {
		name   string
		raw    string
		family Family
		want   string
	}{
		{name: "v4 ip for v4", raw: "1.2.3.4", family: V4, want: "1.2.3.4"},
		{name: "v6 ip for v6", raw: "2001:db8::1", family: V6, want: "2001:db8::1"},
		{name: "whitespace trimmed", raw: "  1.2.3.4\n", family: V4, want: "1.2.3.4"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := d.validate(c.raw, c.family, "test")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}

	for _, c := range []struct {
		name   string
		raw    string
		family Family
	}{
		{name: "v6 ip in v4", raw: "2001:db8::1", family: V4},
		{name: "v4 ip in v6", raw: "1.2.3.4", family: V6},
		{name: "not an ip", raw: "hello", family: V4},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := d.validate(c.raw, c.family, "test"); err == nil {
				t.Fatalf("expected error for %s", c.name)
			}
		})
	}
}

// A caller giving up - a browser leaving or a shutdown - cuts the probe short.
// The source did not fail, so it must not collect a strike.
func TestDetectDoesNotReportCallerCancellation(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	var reported atomic.Int32
	d := NewFromPool(Pool{V4: []Endpoint{{ID: 7, URL: srv.URL}}}, 5)
	d.OnResult = func(uint, error) { reported.Add(1) }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()

	_, err := d.Detect(ctx, V4)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Detect error = %v, want context.Canceled", err)
	}
	if got := reported.Load(); got != 0 {
		t.Fatalf("OnResult called %d time(s), want none for an abandoned walk", got)
	}
}

// A source that runs out of its own time is a failure, not an abandonment. The
// caller's context is still live here, so the outcome must be recorded.
func TestDetectReportsItsOwnTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	var reported atomic.Int32
	d := NewFromPool(Pool{V4: []Endpoint{{ID: 7, URL: srv.URL}}}, 1)
	d.OnResult = func(uint, error) { reported.Add(1) }

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := d.Detect(ctx, V4); err == nil {
		t.Fatal("a source that timed out must fail detection")
	}
	if got := reported.Load(); got != 1 {
		t.Fatalf("OnResult called %d time(s), want one for the timed-out source", got)
	}
}
