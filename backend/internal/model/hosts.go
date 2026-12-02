package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// HostList is a name list stored as a JSON array: the subdomains one DDNS task
// keeps pointed at the same address, and a certificate's subject and SANs.
type HostList []string

func (h HostList) Value() (driver.Value, error) {
	if len(h) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return nil, fmt.Errorf("encode hosts: %w", err)
	}
	return string(raw), nil
}

func (h *HostList) Scan(value any) error {
	var raw []byte
	switch v := value.(type) {
	case nil:
		*h = nil
		return nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return fmt.Errorf("scan hosts: unsupported value type %T", value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		*h = nil
		return nil
	}
	var parsed []string
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("decode hosts: %w", err)
	}
	*h = parsed
	return nil
}

// Strings returns a copy as a plain slice, for handlers that append to it.
func (h HostList) Strings() []string {
	return append([]string(nil), h...)
}
