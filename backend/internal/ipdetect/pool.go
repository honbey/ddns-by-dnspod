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
		e.Path = append([]string(nil), e.Path...)
		out[i] = e
	}
	return out
}

// PoolFromSources builds the pool the detector walks from the stored source
// rows: enabled ones only, in the order the rows are passed. A dotted path
// is split into the segments the JSON walk uses; an empty path means the
// response body is the address itself.
func PoolFromSources(sources []model.IPSource) Pool {
	var p Pool
	for _, s := range sources {
		if !s.Enabled {
			continue
		}
		ep := Endpoint{
			ID:         s.ID,
			URL:        strings.TrimSpace(s.URL),
			TimeoutSec: s.TimeoutSec,
		}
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

// DefaultSource is one entry of the defaults file: the source a family falls
// back to when the database has no enabled row for it.
//
// Defaults carry no row id, so their probes are not recorded on a source: the
// health columns describe rows someone added, not a file shipped with the
// deployment.
type DefaultSource struct {
	Name       string `mapstructure:"name"`
	URL        string `mapstructure:"url"`
	Family     string `mapstructure:"family"`
	Path       string `mapstructure:"path"`
	Comment    string `mapstructure:"comment"`
	TimeoutSec int    `mapstructure:"timeout_sec"`
}

// DefaultPool turns the defaults file into endpoints, skipping a family-free
// entry: an entry without a usable family could not be walked anyway.
func DefaultPool(defaults []DefaultSource) Pool {
	var p Pool
	for _, s := range defaults {
		ep := Endpoint{URL: strings.TrimSpace(s.URL), TimeoutSec: s.TimeoutSec}
		if s.Path != "" {
			ep.Path = strings.Split(s.Path, ".")
		}
		switch strings.ToLower(strings.TrimSpace(s.Family)) {
		case model.IPFamilyV6:
			p.V6 = append(p.V6, ep)
		case model.IPFamilyV4:
			p.V4 = append(p.V4, ep)
		}
	}
	return p
}

// FillDefaults adds the defaults of every family the pool has no source for.
//
// The database wins whenever it names an enabled source for a family: the
// file is a floor under a fresh or emptied pool, not a second list that
// silently outranks what was configured.
func FillDefaults(p Pool, defaults []DefaultSource) Pool {
	fallback := DefaultPool(defaults)
	if len(p.V4) == 0 {
		p.V4 = fallback.V4
	}
	if len(p.V6) == 0 {
		p.V6 = fallback.V6
	}
	return p
}

// HasDefault reports whether the defaults file carries at least one usable
// entry for a family. The API uses it to decide whether emptying a family in
// the database is safe.
func HasDefault(defaults []DefaultSource, family string) bool {
	for _, s := range defaults {
		if strings.EqualFold(strings.TrimSpace(s.Family), family) && strings.TrimSpace(s.URL) != "" {
			return true
		}
	}
	return false
}

// MaxSourceTimeoutSec bounds one source, whether it came from the database or
// the defaults file. Both entry points use it so the limit cannot drift.
const MaxSourceTimeoutSec = 300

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
