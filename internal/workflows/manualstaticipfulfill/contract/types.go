package contract

import (
	"time"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
)

// ExecuteInput 描述在单事务内从自有静态 IP 库存池分配并交付订单所需的完整参数。
type ExecuteInput struct {
	OrderID     uint
	AdminID     uint
	InstanceIDs []uint
	Note        string
	CutoffHours int
	Now         time.Time
}

// ExecuteResult 描述单事务池分配发货成功后的订单、交付与实例快照。
type ExecuteResult struct {
	Order       *orderdomain.Order
	Fulfillment *fulfillmentdomain.Fulfillment
	Instances   []staticipdomain.Instance
}

// Runner 抽象订单池分配发货的单事务执行端口。
type Runner interface {
	Execute(input ExecuteInput) (*ExecuteResult, error)
}
