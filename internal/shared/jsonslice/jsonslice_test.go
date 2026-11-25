package jsonslice

import (
	"reflect"
	"testing"
)

func TestStringsValueAndScan(t *testing.T) {
	value, err := (Strings{"alpha", "beta"}).Value()
	if err != nil {
		t.Fatalf("encode strings: %v", err)
	}
	var decoded Strings
	if err := decoded.Scan(value); err != nil {
		t.Fatalf("scan strings: %v", err)
	}
	if !reflect.DeepEqual(decoded, Strings{"alpha", "beta"}) {
		t.Fatalf("unexpected strings: %#v", decoded)
	}
	if err := decoded.Scan(nil); err != nil || decoded == nil || len(decoded) != 0 {
		t.Fatalf("nil scan must yield an empty non-nil slice: %#v err=%v", decoded, err)
	}
	if err := decoded.Scan(`["gamma","delta"]`); err != nil {
		t.Fatalf("scan string text: %v", err)
	}
	if !reflect.DeepEqual(decoded, Strings{"gamma", "delta"}) {
		t.Fatalf("unexpected string-scanned strings: %#v", decoded)
	}
	if err := decoded.Scan(42); err == nil {
		t.Fatal("expected unsupported scan type to error for Strings")
	}
}

func TestUintsValueAndScan(t *testing.T) {
	value, err := (Uints{1, 2}).Value()
	if err != nil {
		t.Fatalf("encode uints: %v", err)
	}
	var decoded Uints
	if err := decoded.Scan(value); err != nil {
		t.Fatalf("scan uints: %v", err)
	}
	if !reflect.DeepEqual(decoded, Uints{1, 2}) {
		t.Fatalf("unexpected uints: %#v", decoded)
	}
	if err := decoded.Scan(`[3,4]`); err != nil {
		t.Fatalf("scan uints string text: %v", err)
	}
	if !reflect.DeepEqual(decoded, Uints{3, 4}) {
		t.Fatalf("unexpected string-scanned uints: %#v", decoded)
	}
	if err := decoded.Scan(42); err == nil {
		t.Fatal("expected unsupported scan type to error for Uints")
	}
}
