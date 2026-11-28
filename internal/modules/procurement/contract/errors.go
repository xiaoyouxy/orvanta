package contract

import "errors"

var (
	ErrNotFound           = errors.New("procurement order not found")
	ErrExists             = errors.New("procurement order already exists")
	ErrStatusInvalid      = errors.New("procurement order status invalid")
	ErrOrderNotFound      = errors.New("order not found")
	ErrConnectionNotFound = errors.New("site connection not found")
	// ErrUpstreamCancelRefused 上游拒绝取消（订单已在上游付款），需到上游申请退款
	ErrUpstreamCancelRefused = errors.New("upstream refused to cancel order")
	// ErrNoHealthyStaticIPRoute 表示该本地 SKU 归属静态 IP 路由管理，但当前没有健康可用路由。
	ErrNoHealthyStaticIPRoute = errors.New("no healthy static ip route available")
)
