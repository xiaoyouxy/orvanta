package orderreader

import (
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
)

// OrderSource 是 order 存储暴露给 staticip 的只读窄接口。
type OrderSource interface {
	GetByID(id uint) (*orderdomain.Order, error)
}

// Reader 适配 order 存储读取首购交付落库所需的最小订单元数据。
type Reader struct {
	source OrderSource
}

var _ staticipcontract.OrderReader = (*Reader)(nil)

// New 创建订单读取适配器。
func New(source OrderSource) *Reader {
	if source == nil {
		panic("staticip orderreader: source is nil")
	}
	return &Reader{source: source}
}

func (r *Reader) GetOrderMeta(orderID uint) (*staticipcontract.OrderMeta, error) {
	order, err := r.source.GetByID(orderID)
	if err != nil || order == nil {
		return nil, err
	}
	meta := &staticipcontract.OrderMeta{
		OrderID: order.ID,
		OrderNo: order.OrderNo,
		UserID:  order.UserID,
	}
	if len(order.Items) > 0 {
		meta.LocalProductID = order.Items[0].ProductID
		meta.LocalSKUID = order.Items[0].SKUID
	} else if len(order.Children) > 0 && len(order.Children[0].Items) > 0 {
		meta.LocalProductID = order.Children[0].Items[0].ProductID
		meta.LocalSKUID = order.Children[0].Items[0].SKUID
	}
	return meta, nil
}
