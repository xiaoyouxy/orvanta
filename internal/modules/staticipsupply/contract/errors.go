package contract

import "errors"

var (
	ErrInvalidInput            = errors.New("invalid static ip supply input")
	ErrNotFound                = errors.New("static ip supply resource not found")
	ErrProductLineCodeExists   = errors.New("static ip product line code already exists")
	ErrNoHealthyStaticIPRoute  = errors.New("no healthy static ip route available")
	ErrConnectionNotFound      = errors.New("site connection not found")
	ErrConnectionUnsupported   = errors.New("site connection does not support static proxy catalog")
	ErrConnectionInactive      = errors.New("site connection is inactive or disallows new purchase")
	ErrSKUHasNoProductLine     = errors.New("local sku does not belong to any static ip product line")
	ErrRouteAlreadyExists      = errors.New("static ip sku route already exists")
	ErrProductLineNotAvailable = errors.New("no matching static ip product line available")
)
