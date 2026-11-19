package ipdetect

import (
	"fmt"
	"net/url"
	"strings"

	"ddns-by-dnspod/internal/model"
)

// Pool is the ordered source list for each address family. An endpoint with no
// path returns the bare response body; one with a path is parsed as JSON and
// the address is read from that path.
type Pool struct {
	V4 []Endpoint `json:"v4"`
	V6 []Endpoint `json:"v6"`
}

// Empty reports whether neither family has a source left.
func (p Pool) Empty() bool {
	return len(p.V4) == 0 && len(p.V6) == 0
}

// Clone returns a copy whose slices do not alias the receiver.
func (p Pool) Clone() Pool {
	return Pool{V4: cloneEndpoints(p.V4), V6: cloneEndpoints(p.V6)}
}

// cloneEndpoints copies the path slices too: an Endpoint value copy would
// still share the path it points at.
func cloneEndpoints(in []Endpoint) []Endpoint {
	out := make([]Endpoint, len(in))
	for i, e := range in {
		out[i] = Endpoint{URL: e.URL, Path: append([]string(nil), e.Path...)}
	}
	return out
}

// PoolFromSources builds the pool the detector walks from the stored source
// rows: enabled ones only, in the order the rows were created. A dotted path
// is split into the segments the JSON walk uses; an empty path means the
// response body is the address itself.
func PoolFromSources(sources []model.IPSource) Pool {
	var p Pool
	for _, s := range sources {
		if !s.Status {
			continue
		}
		ep := Endpoint{URL: strings.TrimSpace(s.URL)}
		if s.Path != "" {
			ep.Path = strings.Split(s.Path, ".")
		}
		if s.Family == model.IPFamilyV6 {
			p.V6 = append(p.V6, ep)
		} else {
			p.V4 = append(p.V4, ep)
		}
	}
	return p
}

// ValidateSource checks one stored source, so a row that cannot possibly
// answer is refused on the way in rather than failing every run silently.
func ValidateSource(rawURL, dottedPath string) error {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return fmt.Errorf("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url must be an absolute http or https URL")
	}
	// Credentials in the URL end up in the stored row and in every log line
	// that names the endpoint.
	if u.User != nil {
		return fmt.Errorf("url must not carry credentials")
	}
	if dottedPath != "" {
		for _, segment := range strings.Split(dottedPath, ".") {
			if strings.TrimSpace(segment) == "" {
				return fmt.Errorf("path segments cannot be empty")
			}
		}
	}
	return nil
}
