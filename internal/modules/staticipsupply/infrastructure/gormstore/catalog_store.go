package gormstore

import (
	"errors"
	"strings"
	"time"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const dedicatedStaticIPCategorySlug = "static-ip-dedicated-internal"

func (s *Store) CreateDedicatedProduct(product *productdomain.Product) error {
	if product == nil {
		return contract.ErrInvalidInput
	}
	if product.CategoryID == 0 {
		categoryID, err := s.ensureDedicatedCategoryID()
		if err != nil {
			return err
		}
		product.CategoryID = categoryID
	} else {
		var count int64
		if err := s.db.Model(&categorydomain.Category{}).
			Where("deleted_at IS NULL AND id = ?", product.CategoryID).
			Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return contract.ErrInvalidInput
		}
	}
	return s.db.Create(product).Error
}

func (s *Store) ensureDedicatedCategoryID() (uint, error) {
	var cat categorydomain.Category
	err := s.db.Unscoped().Where("slug = ?", dedicatedStaticIPCategorySlug).First(&cat).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, err
		}
		seed := categorydomain.Category{
			Slug: dedicatedStaticIPCategorySlug,
			NameJSON: jsonmap.JSON{
				"zh-CN": "静态 IP 专用（系统保留）",
				"zh-TW": "靜態 IP 專用（系統保留）",
				"en-US": "Static IP Dedicated (System)",
			},
			SortOrder: -100,
			IsActive:  false,
		}
		if err := s.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "slug"}},
			DoNothing: true,
		}).Create(&seed).Error; err != nil {
			return 0, err
		}
		if err := s.db.Unscoped().Where("slug = ?", dedicatedStaticIPCategorySlug).First(&cat).Error; err != nil {
			return 0, err
		}
	}
	if cat.IsActive || cat.DeletedAt != nil {
		if err := s.db.Unscoped().Model(&categorydomain.Category{}).
			Where("id = ?", cat.ID).
			Updates(map[string]any{
				"is_active":  false,
				"deleted_at": nil,
			}).Error; err != nil {
			return 0, err
		}
	}
	return cat.ID, nil
}

func (s *Store) UpdateDedicatedProduct(
	productID uint,
	title, description jsonmap.JSON,
	isActive bool,
	updateAffiliateRate bool,
	affiliateRatePercent *money.Amount,
) error {
	if productID == 0 {
		return contract.ErrInvalidInput
	}
	updates := map[string]any{
		"is_active":  isActive,
		"updated_at": time.Now().UTC(),
	}
	if title != nil {
		updates["title_json"] = title
	}
	if description != nil {
		updates["description_json"] = description
	}
	if updateAffiliateRate {
		if affiliateRatePercent == nil {
			updates["affiliate_rate_percent"] = nil
		} else {
			updates["affiliate_rate_percent"] = money.FromDecimal(affiliateRatePercent.Decimal)
		}
	}
	return s.db.Model(&productdomain.Product{}).
		Where("id = ? AND deleted_at IS NULL", productID).
		Updates(updates).Error
}

func (s *Store) GetSKUByID(skuID uint) (*productdomain.ProductSKU, error) {
	if skuID == 0 {
		return nil, nil
	}
	var sku productdomain.ProductSKU
	if err := s.db.Where("deleted_at IS NULL AND id = ?", skuID).First(&sku).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &sku, nil
}

func (s *Store) GetSKUByProductAndCode(productID uint, skuCode string) (*productdomain.ProductSKU, error) {
	if productID == 0 || strings.TrimSpace(skuCode) == "" {
		return nil, nil
	}
	var sku productdomain.ProductSKU
	err := s.db.Where("deleted_at IS NULL AND product_id = ? AND sku_code = ?", productID, strings.TrimSpace(skuCode)).
		First(&sku).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &sku, nil
}

func (s *Store) ListActiveSKUsByProductIDs(productIDs []uint) ([]productdomain.ProductSKU, error) {
	if len(productIDs) == 0 {
		return []productdomain.ProductSKU{}, nil
	}
	var skus []productdomain.ProductSKU
	if err := s.db.Where("deleted_at IS NULL AND is_active = ? AND product_id IN ?", true, productIDs).
		Order("product_id ASC, sort_order ASC, id ASC").
		Find(&skus).Error; err != nil {
		return nil, err
	}
	return skus, nil
}

func (s *Store) ListSKUsByIDs(skuIDs []uint) ([]productdomain.ProductSKU, error) {
	if len(skuIDs) == 0 {
		return []productdomain.ProductSKU{}, nil
	}
	skus := make([]productdomain.ProductSKU, 0, len(skuIDs))
	for start := 0; start < len(skuIDs); start += repriceChunkSize {
		end := start + repriceChunkSize
		if end > len(skuIDs) {
			end = len(skuIDs)
		}
		var chunk []productdomain.ProductSKU
		if err := s.db.Where("deleted_at IS NULL AND id IN ?", skuIDs[start:end]).Find(&chunk).Error; err != nil {
			return nil, err
		}
		skus = append(skus, chunk...)
	}
	return skus, nil
}

func (s *Store) CreateSKU(sku *productdomain.ProductSKU) error {
	if sku == nil {
		return contract.ErrInvalidInput
	}
	return s.db.Create(sku).Error
}

func (s *Store) UpdateSKU(sku *productdomain.ProductSKU) error {
	if sku == nil || sku.ID == 0 {
		return contract.ErrInvalidInput
	}
	return s.db.Save(sku).Error
}
