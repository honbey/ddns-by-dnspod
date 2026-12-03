package model

import (
	"reflect"
	"testing"
)

func TestHostListValueWritesJSON(t *testing.T) {
	empty, err := HostList(nil).Value()
	if err != nil {
		t.Fatalf("encode empty: %v", err)
	}
	if empty != "[]" {
		t.Fatalf("empty = %v, want []", empty)
	}

	value, err := HostList{"www", "api"}.Value()
	if err != nil {
		t.Fatalf("encode list: %v", err)
	}
	if value != `["www","api"]` {
		t.Fatalf("value = %v", value)
	}
}

func TestHostListScanReadsWhatWasWritten(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  HostList
	}{
		{"null column", nil, nil},
		{"empty column", "", nil},
		{"json null", "null", nil},
		{"string", `["www"]`, HostList{"www"}},
		{"bytes", []byte(`["a","b"]`), HostList{"a", "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got HostList
			if err := got.Scan(tc.value); err != nil {
				t.Fatalf("scan: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestHostListScanRejectsUnreadableValues(t *testing.T) {
	var list HostList
	if err := list.Scan(42); err == nil {
		t.Fatal("want an error for a value that is neither text nor bytes")
	}
	if err := list.Scan("{not json"); err == nil {
		t.Fatal("want an error for broken JSON")
	}
}

// Handlers append to the slice they get back, so it must not share its array
// with the stored list.
func TestHostListStringsCopies(t *testing.T) {
	list := HostList{"www"}
	copied := list.Strings()
	copied[0] = "api"
	if list[0] != "www" {
		t.Fatalf("the copy aliased the original: %v", list)
	}
	if copied[0] != "api" {
		t.Fatalf("copy = %v", copied)
	}
}
