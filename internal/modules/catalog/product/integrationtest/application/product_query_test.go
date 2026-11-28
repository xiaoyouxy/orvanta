package integrationtest

import (
	"errors"
	"strconv"
	"testing"

	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestProductServiceListPublicIncludesChildProductsForParentCategory(t *testing.T) {
	svc, db := newProductServiceForTest(t)

	parent := categorydomain.Category{
		Slug:     "games",
		NameJSON: jsonmap.JSON{"zh-CN": "games"},
	}
	child := categorydomain.Category{
		ParentID: 1,
		Slug:     "steam",
		NameJSON: jsonmap.JSON{"zh-CN": "steam"},
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatalf("create parent category failed: %v", err)
	}
	child.ParentID = parent.ID
	if err := db.Create(&child).Error; err != nil {
		t.Fatalf("create child category failed: %v", err)
	}

	parentProduct := productdomain.Product{
		CategoryID:  parent.ID,
		Slug:        "parent-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "parent-product"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
	}
	childProduct := productdomain.Product{
		CategoryID:  child.ID,
		Slug:        "child-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "child-product"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
	}
	if err := db.Create(&parentProduct).Error; err != nil {
		t.Fatalf("create parent product failed: %v", err)
	}
	if err := db.Create(&childProduct).Error; err != nil {
		t.Fatalf("create child product failed: %v", err)
	}

	products, total, err := svc.Read.ListPublic(strconv.FormatUint(uint64(parent.ID), 10), "", 1, 20)
	if err != nil {
		t.Fatalf("list public products failed: %v", err)
	}
	if total != 2 {
		t.Fatalf("expected total=2, got %d", total)
	}
	if len(products) != 2 {
		t.Fatalf("expected 2 products, got %d", len(products))
	}
}

func TestProductServiceListPublicSortOrderDescending(t *testing.T) {
	svc, db := newProductServiceForTest(t)

	category := categorydomain.Category{
		Slug:     "sort-test",
		NameJSON: jsonmap.JSON{"zh-CN": "sort-test"},
		IsActive: true,
	}
	if err := db.Create(&category).Error; err != nil {
		t.Fatalf("create category failed: %v", err)
	}

	high := productdomain.Product{
		CategoryID:  category.ID,
		Slug:        "high-sort-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "high"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
		SortOrder:   100,
	}
	low := productdomain.Product{
		CategoryID:  category.ID,
		Slug:        "low-sort-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "low"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
		SortOrder:   1,
	}
	if err := db.Create(&high).Error; err != nil {
		t.Fatalf("create high sort product failed: %v", err)
	}
	if err := db.Create(&low).Error; err != nil {
		t.Fatalf("create low sort product failed: %v", err)
	}

	rows, total, err := svc.Read.ListPublic("", "", 1, 20)
	if err != nil {
		t.Fatalf("list public products failed: %v", err)
	}
	if total != 2 {
		t.Fatalf("expected total=2, got %d", total)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 products, got %d", len(rows))
	}
	if rows[0].Slug != "high-sort-product" || rows[1].Slug != "low-sort-product" {
		t.Fatalf("expected high sort_order first, got %s then %s", rows[0].Slug, rows[1].Slug)
	}
}

func TestProductServiceListPublicSortsSKUsDescending(t *testing.T) {
	svc, db := newProductServiceForTest(t)

	category := categorydomain.Category{
		Slug:     "sku-sort-test",
		NameJSON: jsonmap.JSON{"zh-CN": "sku-sort-test"},
		IsActive: true,
	}
	if err := db.Create(&category).Error; err != nil {
		t.Fatalf("create category failed: %v", err)
	}

	product := productdomain.Product{
		CategoryID:  category.ID,
		Slug:        "sku-order-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "sku-order-product"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
		SortOrder:   0,
	}
	if err := db.Create(&product).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}

	high := productdomain.ProductSKU{
		ProductID:      product.ID,
		SKUCode:        "HIGH",
		SpecValuesJSON: jsonmap.JSON{},
		PriceAmount:    money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:       true,
		SortOrder:      100,
	}
	low := productdomain.ProductSKU{
		ProductID:      product.ID,
		SKUCode:        "LOW",
		SpecValuesJSON: jsonmap.JSON{},
		PriceAmount:    money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:       true,
		SortOrder:      1,
	}
	if err := db.Create(&high).Error; err != nil {
		t.Fatalf("create high sort sku failed: %v", err)
	}
	if err := db.Create(&low).Error; err != nil {
		t.Fatalf("create low sort sku failed: %v", err)
	}

	rows, total, err := svc.Read.ListPublic("", "", 1, 20)
	if err != nil {
		t.Fatalf("list public products failed: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("expected exactly 1 product, total=%d len=%d", total, len(rows))
	}
	if len(rows[0].SKUs) != 2 {
		t.Fatalf("expected 2 skus, got %d", len(rows[0].SKUs))
	}
	if rows[0].SKUs[0].SKUCode != "HIGH" || rows[0].SKUs[1].SKUCode != "LOW" {
		t.Fatalf("expected high sort_order sku first, got %s then %s", rows[0].SKUs[0].SKUCode, rows[0].SKUs[1].SKUCode)
	}
}

func TestProductServiceGetAdminByIDIncludesInactiveSKUs(t *testing.T) {
	svc, db := newProductServiceForTest(t)

	product := productdomain.Product{
		CategoryID:  1,
		Slug:        "admin-all-skus-product",
		TitleJSON:   jsonmap.JSON{"zh-CN": "admin-all-skus-product"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
	}
	if err := db.Create(&product).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}

	activeSKU := productdomain.ProductSKU{
		ProductID:      product.ID,
		SKUCode:        "ACTIVE",
		SpecValuesJSON: jsonmap.JSON{},
		PriceAmount:    money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:       true,
		SortOrder:      10,
	}
	inactiveSKU := productdomain.ProductSKU{
		ProductID:      product.ID,
		SKUCode:        "INACTIVE",
		SpecValuesJSON: jsonmap.JSON{},
		PriceAmount:    money.FromDecimal(decimal.NewFromInt(20)),
		IsActive:       false,
		SortOrder:      1,
	}
	if err := db.Create(&activeSKU).Error; err != nil {
		t.Fatalf("create active sku failed: %v", err)
	}
	if err := db.Create(&inactiveSKU).Error; err != nil {
		t.Fatalf("create inactive sku failed: %v", err)
	}
	inactiveSKU.IsActive = false
	if err := db.Save(&inactiveSKU).Error; err != nil {
		t.Fatalf("persist inactive sku failed: %v", err)
	}

	got, err := svc.Read.GetAdminByID(strconv.FormatUint(uint64(product.ID), 10))
	if err != nil {
		t.Fatalf("get admin product failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected product, got nil")
	}
	if len(got.SKUs) != 2 {
		t.Fatalf("expected 2 skus for admin detail, got %d", len(got.SKUs))
	}
	if got.SKUs[0].SKUCode != "ACTIVE" || !got.SKUs[0].IsActive {
		t.Fatalf("expected first sku to be active ACTIVE, got %+v", got.SKUs[0])
	}
	if got.SKUs[1].SKUCode != "INACTIVE" || got.SKUs[1].IsActive {
		t.Fatalf("expected second sku to be inactive INACTIVE, got %+v", got.SKUs[1])
	}
}

func TestStaticIPHiddenProductNoLeakAcrossSixExports(t *testing.T) {
	svc, resellerRepo, db := newProductServiceForResellerPublicTest(t)
	productStore := productgormstore.NewProductStore(db)

	category := categorydomain.Category{
		Slug:     "visibility-test-cat",
		NameJSON: jsonmap.JSON{"zh-CN": "visibility-test-cat"},
		IsActive: true,
	}
	if err := db.Create(&category).Error; err != nil {
		t.Fatalf("create category failed: %v", err)
	}

	owner := userdomain.User{Email: "visibility-reseller@example.test", PasswordHash: "hash"}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("create owner failed: %v", err)
	}
	profile := resellerdomain.Profile{UserID: owner.ID, Status: resellerdomain.ProfileStatusActive}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create reseller profile failed: %v", err)
	}

	seedProduct := func(slug string, isActive bool, visibility string) productdomain.Product {
		t.Helper()
		item := productdomain.Product{
			CategoryID:        category.ID,
			Slug:              slug,
			TitleJSON:         jsonmap.JSON{"zh-CN": slug},
			PriceAmount:       money.FromDecimal(decimal.NewFromInt(10)),
			CatalogVisibility: visibility,
			IsActive:          isActive,
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("create product %s failed: %v", slug, err)
		}
		return item
	}

	activePublic := seedProduct("active-public", true, constants.ProductCatalogVisibilityPublic)
	inactivePublic := seedProduct("inactive-public", false, constants.ProductCatalogVisibilityPublic)
	activeDedicated := seedProduct("active-dedicated", true, constants.ProductCatalogVisibilityDedicatedOnly)
	inactiveDedicated := seedProduct("inactive-dedicated", false, constants.ProductCatalogVisibilityDedicatedOnly)

	assertSlugs := func(label string, rows []productdomain.Product, total int64, want ...string) {
		t.Helper()
		if total != int64(len(want)) || len(rows) != len(want) {
			t.Fatalf("%s: expected total=%d len=%d, got total=%d len=%d", label, len(want), len(want), total, len(rows))
		}
		got := make(map[string]bool, len(rows))
		for _, row := range rows {
			got[row.Slug] = true
		}
		for _, slug := range want {
			if !got[slug] {
				t.Fatalf("%s: missing expected slug %s, got %+v", label, slug, got)
			}
		}
	}

	rows, total, err := svc.Read.ListPublic("", "", 1, 20)
	if err != nil {
		t.Fatalf("ListPublic failed: %v", err)
	}
	assertSlugs("ListPublic", rows, total, activePublic.Slug)

	mainTenant := reseller.MainTenantContext("main.example.test")
	rows, total, err = svc.Read.ListPublicForTenant(mainTenant, resellerRepo, "", "", 1, 20)
	if err != nil {
		t.Fatalf("ListPublicForTenant(main) failed: %v", err)
	}
	assertSlugs("ListPublicForTenant(main)", rows, total, activePublic.Slug)

	resellerTenant := reseller.ResellerTenantContext("shop.example.test", profile.ID, owner.ID, "shop.example.test")
	rows, total, err = svc.Read.ListPublicForTenant(resellerTenant, resellerRepo, "", "", 1, 20)
	if err != nil {
		t.Fatalf("ListPublicForTenant(reseller) failed: %v", err)
	}
	assertSlugs("ListPublicForTenant(reseller)", rows, total, activePublic.Slug)

	gotPublic, err := svc.Read.GetPublicBySlug(activePublic.Slug)
	if err != nil || gotPublic == nil || gotPublic.ID != activePublic.ID {
		t.Fatalf("GetPublicBySlug(activePublic) expected id=%d, got %+v err=%v", activePublic.ID, gotPublic, err)
	}
	if _, err := svc.Read.GetPublicBySlug(activeDedicated.Slug); !errors.Is(err, productcontract.ErrNotFound) {
		t.Fatalf("GetPublicBySlug(activeDedicated) expected ErrNotFound, got %v", err)
	}
	if _, err := svc.Read.GetPublicBySlug(inactiveDedicated.Slug); !errors.Is(err, productcontract.ErrNotFound) {
		t.Fatalf("GetPublicBySlug(inactiveDedicated) expected ErrNotFound, got %v", err)
	}

	rows, total, err = svc.Read.ListPublicExact(strconv.FormatUint(uint64(category.ID), 10), 1, 20)
	if err != nil {
		t.Fatalf("ListPublicExact failed: %v", err)
	}
	assertSlugs("ListPublicExact", rows, total, activePublic.Slug)

	rows, total, err = productStore.List(productcontract.ListFilter{Page: 1, PageSize: 100, OnlyActive: true})
	if err != nil {
		t.Fatalf("productStore.List(OnlyActive) failed: %v", err)
	}
	assertSlugs("productStore.List(OnlyActive)", rows, total, activePublic.Slug)

	rows, total, err = svc.Read.ListForUpstreamSync(nil, false, 1, 20)
	if err != nil {
		t.Fatalf("ListForUpstreamSync(includeInactive=false) failed: %v", err)
	}
	assertSlugs("ListForUpstreamSync(active)", rows, total, activePublic.Slug)

	rows, total, err = svc.Read.ListForUpstreamSync(nil, true, 1, 20)
	if err != nil {
		t.Fatalf("ListForUpstreamSync(includeInactive=true) failed: %v", err)
	}
	assertSlugs("ListForUpstreamSync(includeInactive)", rows, total, activePublic.Slug, inactivePublic.Slug)

	byID, err := productStore.GetByID(strconv.FormatUint(uint64(activeDedicated.ID), 10))
	if err != nil || byID == nil || byID.ID != activeDedicated.ID || byID.CatalogVisibility != constants.ProductCatalogVisibilityDedicatedOnly {
		t.Fatalf("GetByID(activeDedicated) expected dedicated product, got %+v err=%v", byID, err)
	}

	byIDs, err := productStore.ListByIDs([]uint{activePublic.ID, activeDedicated.ID, inactiveDedicated.ID})
	if err != nil {
		t.Fatalf("ListByIDs failed: %v", err)
	}
	assertSlugs("ListByIDs", byIDs, int64(len(byIDs)), activePublic.Slug, activeDedicated.Slug, inactiveDedicated.Slug)

	adminByID, err := svc.Read.GetAdminByID(strconv.FormatUint(uint64(activeDedicated.ID), 10))
	if err != nil || adminByID == nil || adminByID.ID != activeDedicated.ID {
		t.Fatalf("GetAdminByID(activeDedicated) expected id=%d, got %+v err=%v", activeDedicated.ID, adminByID, err)
	}

	adminRows, adminTotal, err := svc.Read.ListAdmin("", "", "", "", nil, nil, 0, 1, 20)
	if err != nil {
		t.Fatalf("ListAdmin failed: %v", err)
	}
	assertSlugs("ListAdmin", adminRows, adminTotal, activePublic.Slug, inactivePublic.Slug, activeDedicated.Slug, inactiveDedicated.Slug)
}
