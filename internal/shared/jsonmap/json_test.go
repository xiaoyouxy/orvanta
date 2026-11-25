package jsonmap

import (
	"reflect"
	"testing"
)

func TestJSONDatabaseRoundTrip(t *testing.T) {
	original := JSON{
		"enabled": true,
		"name":    "storefront",
		"nested":  map[string]interface{}{"count": float64(2)},
	}

	encoded, err := original.Value()
	if err != nil {
		t.Fatalf("encode JSON value: %v", err)
	}

	var decoded JSON
	if err := decoded.Scan(encoded); err != nil {
		t.Fatalf("scan JSON value: %v", err)
	}
	if !reflect.DeepEqual(decoded, original) {
		t.Fatalf("JSON round trip mismatch\nwant: %#v\ngot:  %#v", original, decoded)
	}
}

func TestJSONScanNilCreatesEmptyObject(t *testing.T) {
	value := JSON{"stale": true}
	if err := value.Scan(nil); err != nil {
		t.Fatalf("scan nil JSON: %v", err)
	}
	if value == nil || len(value) != 0 {
		t.Fatalf("scan nil should create an empty object, got %#v", value)
	}
}

func TestJSONNilDatabaseValueStaysNull(t *testing.T) {
	var value JSON
	encoded, err := value.Value()
	if err != nil {
		t.Fatalf("encode nil JSON: %v", err)
	}
	if encoded != nil {
		t.Fatalf("nil JSON should produce a NULL driver value, got %#v", encoded)
	}
}

func TestJSONScanSQLiteTextString(t *testing.T) {
	rawText := `{"schema":"static_ip_v1","action":"purchase","items":[{"ip":"198.51.100.10"}]}`
	var decoded JSON
	if err := decoded.Scan(rawText); err != nil {
		t.Fatalf("scan SQLite TEXT string: %v", err)
	}
	if decoded["schema"] != "static_ip_v1" || decoded["action"] != "purchase" {
		t.Fatalf("expected SQLite TEXT JSON to decode cleanly, got %#v", decoded)
	}

	var empty JSON
	if err := empty.Scan("   "); err != nil {
		t.Fatalf("scan whitespace string: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected whitespace string to produce empty JSON object, got %#v", empty)
	}
}

func TestJSONScanUnsupportedTypeReturnsError(t *testing.T) {
	var decoded JSON
	if err := decoded.Scan(12345); err == nil {
		t.Fatal("expected unsupported scan type to return an error instead of silently succeeding")
	}
}
