package contract

import "errors"

var (
	ErrNotFound                = errors.New("static ip resource not found")
	ErrForbidden               = errors.New("static ip access forbidden")
	ErrInvalidInput            = errors.New("static ip invalid input")
	ErrConnectionNotFound      = errors.New("static ip connection not found")
	ErrConnectionUnsupported   = errors.New("connection protocol does not support static proxy")
	ErrProductNotFound         = errors.New("local product not found")
	ErrSKUNotFound             = errors.New("local sku not found")
	ErrSKUMismatch             = errors.New("local sku does not belong to local product")
	ErrInvalidRenewPlan        = errors.New("invalid static ip renew plan")
	ErrMemberOrderRequired     = errors.New("static ip order must belong to a registered member")
	ErrProviderUnavailable     = errors.New("static ip provider returned empty response")
	ErrImportTargetUnavailable = errors.New("static ip import requires an unbound single-SKU product")
	ErrImportCategoryInvalid   = errors.New("static ip import category is invalid")
	ErrImportCurrency          = errors.New("static ip quick import requires a CNY storefront")
	ErrImportConnection        = errors.New("static ip import requires an active connection allowing purchases")
	ErrRenewNotAllowed         = errors.New("static ip renewal is disabled on this connection")
	ErrRenewCrossConnection    = errors.New("batch renewal instances must belong to the same connection")
	ErrInstanceNotRenewable    = errors.New("static ip instance status does not allow renewal")
	ErrRenewPlanMismatch       = errors.New("renew plan does not match selected static ip instances")
	ErrRenewOrderCreateFailed  = errors.New("failed to create static ip renew order")
)
