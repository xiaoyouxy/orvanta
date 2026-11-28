package gormstore

import (
	"errors"
	"strings"
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"gorm.io/gorm"
)

func (s *Store) CreateDedicatedProduct(product *productdomain.Product) error {
	if product == nil {
		return contract.ErrInvalidInput
	}
	return s.db.Create(product).Error
}

func (s *Store) UpdateDedicatedProduct(productID uint, title, description jsonmap.JSON, isActive bool) error {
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
