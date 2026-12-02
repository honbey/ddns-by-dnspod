package model

import (
	"database/sql/driver"
)

// HostList is a name list stored as a JSON array: the subdomains one DDNS task
// keeps pointed at the same address, and a certificate's subject and SANs.
type HostList []string

func (h HostList) Value() (driver.Value, error) {
	if len(h) == 0 {
		return "[]", nil
	}
	return encodeJSONColumn("hosts", h)
}

func (h *HostList) Scan(value any) error {
	var parsed []string
	ok, err := decodeJSONColumn("hosts", value, &parsed)
	if err != nil {
		return err
	}
	if ok {
		*h = parsed
	} else {
		*h = nil
	}
	return nil
}

// Strings returns a copy as a plain slice, for handlers that append to it.
func (h HostList) Strings() []string {
	return append([]string(nil), h...)
}
