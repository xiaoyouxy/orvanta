package staticipsupplybootstrap

import (
	"strconv"

	memberlevelcontract "github.com/dujiao-next/internal/modules/memberlevel/contract"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/shopspring/decimal"
)

type memberPricingAdapter struct {
	levels      memberlevelcontract.LevelRepository
	levelPrices memberlevelcontract.PriceRepository
	userPrices  memberlevelcontract.UserPriceRepository
}

var _ staticipsupplycontract.MemberPricingLoader = (*memberPricingAdapter)(nil)

type batchMemberPriceBook struct {
	discountRate decimal.Decimal
	levelPrices  map[string]decimal.Decimal
	userPrices   map[string]decimal.Decimal
}

func (a *memberPricingAdapter) LoadBatch(userID, memberLevelID uint, productIDs []uint) (staticipsupplycontract.MemberPriceResolver, error) {
	book := &batchMemberPriceBook{
		levelPrices: make(map[string]decimal.Decimal),
		userPrices:  make(map[string]decimal.Decimal),
	}
	if memberLevelID > 0 && a.levels != nil {
		level, err := a.levels.GetByID(memberLevelID)
		if err != nil {
			return nil, err
		}
		if level != nil && level.IsActive {
			book.discountRate = level.DiscountRate.Decimal
			if a.levelPrices != nil && len(productIDs) > 0 {
				prices, err := a.levelPrices.ListByLevelAndProducts(memberLevelID, productIDs)
				if err != nil {
					return nil, err
				}
				for _, p := range prices {
					amt := p.PriceAmount.Decimal.Round(2)
					if amt.GreaterThan(decimal.Zero) {
						book.levelPrices[priceKey(p.ProductID, p.SKUID)] = amt
					}
				}
			}
		}
	}
	if userID > 0 && a.userPrices != nil {
		prices, _, err := a.userPrices.ListByUser(userID, 0, 0)
		if err != nil {
			return nil, err
		}
		for _, p := range prices {
			amt := p.PriceAmount.Decimal.Round(2)
			if amt.GreaterThan(decimal.Zero) {
				book.userPrices[priceKey(p.ProductID, p.SKUID)] = amt
			}
		}
	}
	return book, nil
}

func (b *batchMemberPriceBook) Resolve(productID, skuID uint, basePrice decimal.Decimal) (decimal.Decimal, bool) {
	best := basePrice
	hit := false

	// Member level precedence: SKU override > product override > level discount rate.
	if skuPrice, ok := b.levelPrices[priceKey(productID, skuID)]; ok {
		if skuPrice.LessThan(best) {
			best, hit = skuPrice, true
		}
	} else if prodPrice, ok := b.levelPrices[priceKey(productID, 0)]; ok {
		if prodPrice.LessThan(best) {
			best, hit = prodPrice, true
		}
	} else if b.discountRate.GreaterThan(decimal.Zero) && b.discountRate.LessThan(decimal.NewFromInt(100)) {
		discounted := basePrice.Mul(b.discountRate).Div(decimal.NewFromInt(100)).Round(2)
		if discounted.LessThan(best) {
			best, hit = discounted, true
		}
	}

	// User-exclusive price wins only when strictly lower than the resolved member price.
	if userSKU, ok := b.userPrices[priceKey(productID, skuID)]; ok {
		if userSKU.LessThan(best) {
			return userSKU, true
		}
	} else if userProd, ok := b.userPrices[priceKey(productID, 0)]; ok {
		if userProd.LessThan(best) {
			return userProd, true
		}
	}
	return best, hit
}

func priceKey(productID, skuID uint) string {
	return strconv.FormatUint(uint64(productID), 10) + ":" + strconv.FormatUint(uint64(skuID), 10)
}
