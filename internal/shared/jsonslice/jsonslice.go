package jsonslice

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// Strings is a JSON-backed string slice suitable for SQL value/scan contracts.
type Strings []string

func (items Strings) Value() (driver.Value, error) {
	if items == nil {
		return nil, nil
	}
	return json.Marshal(items)
}

func (items *Strings) Scan(value interface{}) error {
	if value == nil {
		*items = Strings{}
		return nil
	}
	data, err := extractJSONBytes(value)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		*items = Strings{}
		return nil
	}
	return json.Unmarshal(data, items)
}

// Uints is a JSON-backed unsigned-integer slice suitable for SQL value/scan contracts.
type Uints []uint

func (items Uints) Value() (driver.Value, error) {
	if items == nil {
		return nil, nil
	}
	return json.Marshal(items)
}

func (items *Uints) Scan(value interface{}) error {
	if value == nil {
		*items = Uints{}
		return nil
	}
	data, err := extractJSONBytes(value)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		*items = Uints{}
		return nil
	}
	return json.Unmarshal(data, items)
}

func extractJSONBytes(value interface{}) ([]byte, error) {
	switch typed := value.(type) {
	case []byte:
		return typed, nil
	case string:
		return []byte(typed), nil
	default:
		return nil, fmt.Errorf("jsonslice: unsupported scan type %T", value)
	}
}
