package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// The JSON-backed columns (HostList, HeaderMap, NotificationList) all store one
// encoded value in a TEXT column and read it back the same way. These two
// helpers are the single implementation; only the empty literal and the type
// differ, so the three scanners cannot drift apart.

func encodeJSONColumn(kind string, value any) (driver.Value, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", kind, err)
	}
	return string(raw), nil
}

// decodeJSONColumn reports whether the stored value carried something to
// decode. SQL NULL, an empty column and the literal JSON null all mean "not
// stored", so all three columns share that same meaning.
func decodeJSONColumn(kind string, value any, dst any) (bool, error) {
	var raw []byte
	switch v := value.(type) {
	case nil:
		return false, nil
	case string:
		raw = []byte(v)
	case []byte:
		raw = v
	default:
		return false, fmt.Errorf("scan %s: unsupported value type %T", kind, value)
	}
	if len(raw) == 0 || string(raw) == "null" {
		return false, nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("decode %s: %w", kind, err)
	}
	return true, nil
}
