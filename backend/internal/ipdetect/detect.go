// Package ipdetect detects the public IP of this host, with separate IPv4 and IPv6 pools.
package ipdetect

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Family is an IP address family, matching a DNS record type
type Family string

const (
	// V4 maps to A records
	V4 Family = "A"
	// V6 maps to AAAA records
	V6 Family = "AAAA"
)

// defaultTimeoutSec is how long one source gets before the next one is tried.
//
// Sources are probed one at a time, so this is also how long a failover to the
// next source takes when one is broken. It is generous on purpose: a run
// happens every few minutes, far slower than the DNS TTL it feeds, so there is
// no reason to give up on a source quickly.
const defaultTimeoutSec = 30

// Endpoint is one IP detection source. Path is optional: when set, the
// response is parsed as JSON and the address is read from that path; otherwise
// the bare response body is used directly.
//
// ID names the ip_pool row this endpoint came from, or 0 for a source of the
// defaults file: it is what lets the detector record an outcome on the right
// row.
type Endpoint struct {
	ID         uint     `json:"-"`
	URL        string   `json:"url"`
	Path       []string `json:"path,omitempty"`
	TimeoutSec int      `json:"-"`
}

// Detector probes the public IP, trying the pool in order and returning the first success
type Detector struct {
	// The pool is swapped as a whole, never mutated in place: a settings save
	// must not race a run that is already walking the old list.
	pool    atomic.Pointer[Pool]
	Timeout time.Duration
	client  *http.Client

	// OnResult, when set, is called with the row id of every source that was
	// actually probed and the reason it failed (nil on success). A source of
	// the defaults file has no row and is not reported. It runs on the walk's
	// own goroutine, so an implementation must not call back into Detect.
	OnResult func(id uint, err error)

	// The walk in progress per family, if any: concurrent callers share it.
	mu       sync.Mutex
	v4Flight *flight
	v6Flight *flight
}

// flight is one pool walk several callers wait on.
type flight struct {
	done chan struct{}
	ip   string
	err  error
}

// New builds a detector
func New(v4, v6 []string, timeoutSec int) *Detector {
	return NewWithJSON(v4, v6, nil, nil, timeoutSec)
}

// NewWithJSON builds a detector with additional JSON-returning sources for each family.
//
// The JSON sources come after the plain ones: they are a fallback for hosts
// whose only usable service returns a document, and must not outrank a plain one.
func NewWithJSON(v4, v6 []string, v4JSON, v6JSON []Endpoint, timeoutSec int) *Detector {
	var p Pool
	for _, u := range v4 {
		p.V4 = append(p.V4, Endpoint{URL: u})
	}
	for _, u := range v6 {
		p.V6 = append(p.V6, Endpoint{URL: u})
	}
	p.V4 = append(p.V4, v4JSON...)
	p.V6 = append(p.V6, v6JSON...)
	return NewFromPool(p, timeoutSec)
}

// NewFromPool builds a detector from an ordered source list.
func NewFromPool(p Pool, timeoutSec int) *Detector {
	if timeoutSec <= 0 {
		timeoutSec = defaultTimeoutSec
	}
	d := &Detector{
		Timeout: time.Duration(timeoutSec) * time.Second,
		client:  &http.Client{Timeout: time.Duration(timeoutSec) * time.Second},
	}
	d.SetPool(p)
	return d
}

// SetPool replaces the sources later runs walk.
//
// A run already in flight keeps the pool it started with: replacing a broken
// source must not tear the address out from under a request halfway through it.
func (d *Detector) SetPool(p Pool) {
	snapshot := p.Clone()
	d.pool.Store(&snapshot)
}

// Pool returns the sources currently in use.
func (d *Detector) Pool() Pool {
	if p := d.pool.Load(); p != nil {
		return p.Clone()
	}
	return Pool{}
}

// Detect probes the public IP for an address family.
// The result is validated against the family so an IPv4 never lands in an AAAA record.
//
// Concurrent callers for the same family share one walk of the pool: a Run All
// fires several task runs at once, and every one of them needs the same
// answer. A caller that gives up while it waits stops waiting; the walk itself
// belongs to the caller that started it.
//
// The pool is walked one source at a time, in configuration order, and the
// first usable answer wins. Probing every source at once used to be the way,
// but a run happens every few minutes while the DNS TTL is ten times that, so
// there is nothing to gain from asking six services the same question at the
// same moment: the preferred source answers on its own in the common case, and
// the rest are only asked when it cannot.
//
// Each source gets its own deadline, so a hanging one cannot hold up the next
// for longer than the configured timeout, and the caller's context still caps
// the whole call.
func (d *Detector) Detect(ctx context.Context, family Family) (string, error) {
	d.mu.Lock()
	slot := &d.v4Flight
	if family == V6 {
		slot = &d.v6Flight
	}
	if *slot != nil {
		f := *slot
		d.mu.Unlock()
		select {
		case <-f.done:
			return f.ip, f.err
		case <-ctx.Done():
			return "", fmt.Errorf("detection aborted: %w", ctx.Err())
		}
	}
	f := &flight{done: make(chan struct{})}
	*slot = f
	d.mu.Unlock()

	f.ip, f.err = d.detect(ctx, family)

	d.mu.Lock()
	*slot = nil
	d.mu.Unlock()
	close(f.done)
	return f.ip, f.err
}

// detect is the walk itself, run once per family even when several callers ask
// at the same time.
func (d *Detector) detect(ctx context.Context, family Family) (string, error) {
	var endpoints []Endpoint
	if p := d.pool.Load(); p != nil {
		endpoints = p.V4
		if family == V6 {
			endpoints = p.V6
		}
	}

	var lastErr error

	// sourcesLeft drives the per-source deadline below
	sourcesLeft := len(endpoints)

	// sourceDeadline caps one source by its share of what is left of the
	// caller's budget, rather than giving each of them the full timeout: with
	// several sources that hang, the pool used up the budget before reaching
	// the last ones and the failure read like they had all failed.
	//
	// The share includes the source being tried, which is why the count below
	// has to still be whole when this runs.
	sourceDeadline := func() time.Duration {
		left := sourcesLeft
		if left < 1 {
			left = 1
		}
		deadline := d.Timeout
		if due, ok := ctx.Deadline(); ok {
			if share := time.Until(due) / time.Duration(left); share < deadline {
				deadline = share
			}
		}
		return deadline
	}

	// report hands the outcome of one probe to the health recorder, if any.
	report := func(e Endpoint, err error) {
		if d.OnResult != nil && e.ID != 0 {
			d.OnResult(e.ID, err)
		}
	}

	// try returns the address when this source answered with a usable one
	try := func(e Endpoint) (string, bool) {
		if ctx.Err() != nil {
			return "", false
		}

		deadline := sourceDeadline()
		sourcesLeft--
		// A source may bound itself tighter than the walk does, so one slow
		// service cannot use up the share the rest of the pool needs.
		if e.TimeoutSec > 0 {
			if own := time.Duration(e.TimeoutSec) * time.Second; own < deadline {
				deadline = own
			}
		}
		// Nothing left to hand out: reported as an abort below rather than as a
		// source that answered nothing, which a zero or negative timeout would
		// make every remaining source look like.
		if deadline <= 0 {
			return "", false
		}

		probeCtx, cancel := context.WithTimeout(ctx, deadline)
		defer cancel()

		raw, err := d.fetch(probeCtx, e.URL)
		if err == nil && len(e.Path) > 0 {
			raw, err = extractJSONPath(raw, e.Path)
			if err != nil {
				err = fmt.Errorf("%s JSON parse failed: %w", e.URL, err)
			}
		}
		if err == nil {
			var ip string
			if ip, err = d.validate(raw, family, e.URL); err == nil {
				report(e, nil)
				return ip, true
			}
		}
		if err != nil && ctx.Err() != nil {
			// The caller abandoned the walk - a browser left or the process is
			// shutting down - and the request was cut short with it. That is not
			// the source failing; recording it would turn a restart into a strike.
			// A timeout of the probe's own leaves ctx.Err() nil and is still a
			// failure, reported below.
			lastErr = err
			return "", false
		}
		report(e, err)
		lastErr = err
		return "", false
	}

	for _, endpoint := range endpoints {
		if ip, ok := try(endpoint); ok {
			return ip, nil
		}
	}

	// Checked before the stored error: when the caller's deadline ran out while
	// the pool was being walked, that cancellation is why detection failed, not
	// whichever source happened to be tried last.
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("detection aborted: %w", err)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("endpoint pool is empty")
	}
	// Sequential probing makes this the failure of the last source tried, which
	// is enough to see why none of them worked
	return "", fmt.Errorf("every detection endpoint failed: %w", lastErr)
}

// ProbeEndpoint asks one source and returns the address it answered with.
//
// It is what the settings page's test button runs: the pool walk only reports
// the last failure of a whole family, which says nothing about the one source
// being edited. The outcome is not recorded on the row here; the caller
// decides whether a manual probe counts as health.
func (d *Detector) ProbeEndpoint(ctx context.Context, ep Endpoint, family Family) (string, error) {
	timeout := d.Timeout
	if ep.TimeoutSec > 0 && time.Duration(ep.TimeoutSec)*time.Second < timeout {
		timeout = time.Duration(ep.TimeoutSec) * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, err := d.fetch(probeCtx, ep.URL)
	if err != nil {
		return "", err
	}
	if len(ep.Path) > 0 {
		raw, err = extractJSONPath(raw, ep.Path)
		if err != nil {
			return "", fmt.Errorf("%s JSON parse failed: %w", ep.URL, err)
		}
	}
	return d.validate(raw, family, ep.URL)
}

// validate checks that raw is a legal IP of the requested family.
func (d *Detector) validate(raw string, family Family, endpoint string) (string, error) {
	raw = strings.TrimSpace(raw)
	ip := net.ParseIP(raw)
	if ip == nil {
		// The response body is deliberately not included: it may hold
		// unrelated upstream content and ends up in logs.
		return "", fmt.Errorf("%s did not return a valid IP (response length %d)", endpoint, len(raw))
	}
	isV4 := ip.To4() != nil
	switch {
	case family == V4 && !isV4:
		return "", fmt.Errorf("%s returned an IPv6 address but IPv4 is required: %s", endpoint, raw)
	case family == V6 && isV4:
		return "", fmt.Errorf("%s returned an IPv4 address but IPv6 is required: %s", endpoint, raw)
	}
	return ip.String(), nil
}

// extractJSONPath walks path from the JSON root and returns the string at that node.
// An empty path defaults to ["ip"].
func extractJSONPath(raw string, path []string) (string, error) {
	if len(path) == 0 {
		path = []string{"ip"}
	}
	var doc interface{}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "", err
	}
	cur := doc
	for _, key := range path {
		obj, ok := cur.(map[string]interface{})
		if !ok {
			return "", fmt.Errorf("path %q not found", key)
		}
		cur, ok = obj[key]
		if !ok {
			return "", fmt.Errorf("path %q not found", key)
		}
	}
	s, ok := cur.(string)
	if !ok {
		return "", fmt.Errorf("path %v is not a string", path)
	}
	return s, nil
}

func (d *Detector) fetch(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ddns-by-dnspod/1.0")

	resp, err := d.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	// Cap the read size so a malformed response cannot exhaust memory
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// Key returns the short family name ("v4" / "v6").
//
// The Family value itself is a DNS record type, which is the right thing when
// talking to DNSPod but wrong anywhere the address is not tied to a record,
// such as the public IP change history.
func (f Family) Key() string {
	if f == V6 {
		return "v6"
	}
	return "v4"
}

// FamilyOf derives the address family from a record type
func FamilyOf(recordType string) Family {
	if strings.EqualFold(recordType, "AAAA") {
		return V6
	}
	return V4
}
