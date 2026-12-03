package notifier

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The binding supplies a title, a rendered body and tags; the transport turns
// them into headers and a body. What is worth pinning here is that the extras
// win, a title cannot smuggle a second header through a line break, and the
// reserved headers stay under the sender's control.
func TestSendNtfyBindingExtras(t *testing.T) {
	var got http.Header
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	// The loopback allow list is what lets the test server be reached at all.
	s := New(nil, Config{AllowPrivate: []string{"127.0.0.1/32", "::1/128"}})
	msg := Message{
		Title:     "built-in",
		Content:   "built-in body",
		Status:    "OK",
		Domain:    "example.com",
		SubDomain: "home",
		NewIP:     "1.2.3.4",
	}

	cfg := NtfyConfig{Server: srv.URL, Topic: "ddns"}
	extra := Extras{
		Title: "home.example.com OK",
		Body:  "home is now 1.2.3.4",
		Tags:  "house,ddns",
	}
	if err := s.SendNtfy(cfg, msg, extra); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.Get("Title") != "home.example.com OK" {
		t.Fatalf("title = %q", got.Get("Title"))
	}
	if body != "home is now 1.2.3.4" {
		t.Fatalf("body = %q", body)
	}
	if got.Get("Tags") != "house,ddns" {
		t.Fatalf("tags = %q", got.Get("Tags"))
	}

	// Empty extras keep the message's own wording instead of rendering nothing.
	if err := s.SendNtfy(cfg, msg, Extras{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.Get("Title") != "built-in" || body != "built-in body" {
		t.Fatalf("empty extras should keep defaults, title = %q body = %q", got.Get("Title"), body)
	}

	extra.Title = "example.com\r\nX-Injected: yes"
	if err := s.SendNtfy(cfg, msg, extra); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.Get("X-Injected") != "" {
		t.Fatalf("title smuggled a header: %v", got)
	}
	if strings.ContainsAny(got.Get("Title"), "\r\n") {
		t.Fatalf("title kept a line break: %q", got.Get("Title"))
	}

	// Custom headers go out, but the reserved ones stay under the sender's
	// fields, and a line break in a value cannot split the request.
	cfg.Priority = 3
	extra.Headers = map[string]string{
		"X-Trace":  "abc",
		"Priority": "5\r\nX-Smuggled: 1",
		"priority": "5",
	}
	if err := s.SendNtfy(cfg, msg, extra); err != nil {
		t.Fatalf("send: %v", err)
	}
	if got.Get("X-Trace") != "abc" {
		t.Fatalf("custom header missing: %v", got)
	}
	if got.Get("X-Smuggled") != "" {
		t.Fatalf("value kept a line break: %v", got)
	}
	if got.Get("Priority") != "3" {
		t.Fatalf("reserved header was overridden: %q", got.Get("Priority"))
	}
}
