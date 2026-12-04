package gormstore

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func openTestStore(t *testing.T) (*Store, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:affiliate_store_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(db), db
}

func createTestProfile(t *testing.T, store *Store, userID uint, code string) *affiliatedomain.Profile {
	t.Helper()
	profile := &affiliatedomain.Profile{
		UserID: userID, AffiliateCode: code, Status: constants.AffiliateProfileStatusActive,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := store.CreateProfile(profile); err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return profile
}

func TestStoreExcludesSoftDeletedAffiliateRows(t *testing.T) {
	store, db := openTestStore(t)
	user := &userdomain.User{Email: "affiliate-store@example.com", PasswordHash: "x", DisplayName: "affiliate", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	profile := createTestProfile(t, store, user.ID, "AFFSTORE")
	commission := &affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            10,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(12)),
		Status:             constants.AffiliateCommissionStatusAvailable,
	}
	if err := store.CreateCommission(commission); err != nil {
		t.Fatalf("create commission: %v", err)
	}
	request := &affiliatedomain.WithdrawRequest{
		AffiliateProfileID: profile.ID,
		Amount:             money.FromDecimal(decimal.NewFromInt(5)),
		Channel:            "usdt",
		Account:            "T-address",
		Status:             constants.AffiliateWithdrawStatusPendingReview,
	}
	if err := store.CreateWithdraw(request); err != nil {
		t.Fatalf("create withdraw: %v", err)
	}

	deletedAt := time.Now()
	for _, target := range []struct {
		model interface{}
		id    uint
	}{
		{model: &affiliatedomain.Profile{}, id: profile.ID},
		{model: &affiliatedomain.Commission{}, id: commission.ID},
		{model: &affiliatedomain.WithdrawRequest{}, id: request.ID},
	} {
		if err := db.Model(target.model).Where("id = ?", target.id).Update("deleted_at", deletedAt).Error; err != nil {
			t.Fatalf("mark deleted: %v", err)
		}
	}

	if row, err := store.GetProfileByID(profile.ID); err != nil || row != nil {
		t.Fatalf("deleted profile leaked through GetProfileByID: row=%+v err=%v", row, err)
	}
	profiles, total, err := store.ListProfiles(affiliatecontract.ProfileListFilter{Page: 1, PageSize: 20})
	if err != nil || total != 0 || len(profiles) != 0 {
		t.Fatalf("deleted profile leaked through ListProfiles: total=%d rows=%d err=%v", total, len(profiles), err)
	}
	if row, err := store.GetCommissionByOrderAndProfile(commission.OrderID, profile.ID, commission.CommissionType); err != nil || row != nil {
		t.Fatalf("deleted commission leaked: row=%+v err=%v", row, err)
	}
	commissions, total, err := store.ListCommissions(affiliatecontract.CommissionListFilter{Page: 1, PageSize: 20})
	if err != nil || total != 0 || len(commissions) != 0 {
		t.Fatalf("deleted commission leaked through list: total=%d rows=%d err=%v", total, len(commissions), err)
	}
	if row, err := store.GetWithdrawByID(request.ID); err != nil || row != nil {
		t.Fatalf("deleted withdraw leaked: row=%+v err=%v", row, err)
	}
}

func TestStoreDoesNotPreloadSoftDeletedCommissionOrder(t *testing.T) {
	store, db := openTestStore(t)
	user := &userdomain.User{Email: "affiliate-deleted-order@example.com", PasswordHash: "x", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	profile := createTestProfile(t, store, user.ID, "AFFDELETEDORDER")
	order := &orderdomain.Order{
		OrderNo:  "AFF-DELETED-ORDER",
		Status:   constants.OrderStatusPaid,
		Currency: "USD",
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	commission := &affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(12)),
		Status:             constants.AffiliateCommissionStatusAvailable,
	}
	if err := store.CreateCommission(commission); err != nil {
		t.Fatalf("create commission: %v", err)
	}
	deletedAt := time.Now()
	if err := db.Model(order).Update("deleted_at", &deletedAt).Error; err != nil {
		t.Fatalf("soft delete order: %v", err)
	}

	rows, total, err := store.ListCommissions(affiliatecontract.CommissionListFilter{
		Page:     1,
		PageSize: 20,
		OrderID:  order.ID,
	})
	if err != nil {
		t.Fatalf("list commissions: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("expected commission to remain visible, total=%d rows=%d", total, len(rows))
	}
	if rows[0].Order.ID != 0 {
		t.Fatalf("soft-deleted order leaked through preload: %+v", rows[0].Order)
	}
}

func TestStoreWithinTransactionRollsBack(t *testing.T) {
	store, db := openTestStore(t)
	wantErr := errors.New("rollback")
	err := store.WithinTransaction(func(tx affiliatecontract.Store) error {
		if err := tx.CreateProfile(&affiliatedomain.Profile{
			UserID: 99, AffiliateCode: "AFFROLLBACK", Status: constants.AffiliateProfileStatusActive,
		}); err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected rollback error, got %v", err)
	}
	var count int64
	if err := db.Model(&affiliatedomain.Profile{}).Where("affiliate_code = ?", "AFFROLLBACK").Count(&count).Error; err != nil {
		t.Fatalf("count profiles: %v", err)
	}
	if count != 0 {
		t.Fatalf("transaction committed %d profile rows", count)
	}
}

func TestStoreGetProfileByIDForUpdateAndSumDeferredDeduct(t *testing.T) {
	store, db := openTestStore(t)
	if err := db.AutoMigrate(&affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate withdraw: %v", err)
	}
	user := userdomain.User{Email: "lock-test@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	profile := affiliatedomain.Profile{UserID: user.ID, AffiliateCode: "LOCKTEST", Status: constants.AffiliateProfileStatusActive}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create profile: %v", err)
	}
	locked, err := store.GetProfileByIDForUpdate(profile.ID)
	if err != nil || locked == nil || locked.ID != profile.ID {
		t.Fatalf("GetProfileByIDForUpdate failed: %+v err=%v", locked, err)
	}

	req1 := affiliatedomain.WithdrawRequest{AffiliateProfileID: profile.ID, Amount: money.FromDecimal(decimal.NewFromInt(20)), Channel: "usdt", Account: "a1", Status: constants.AffiliateWithdrawStatusPendingReview}
	req2 := affiliatedomain.WithdrawRequest{AffiliateProfileID: profile.ID, Amount: money.FromDecimal(decimal.NewFromInt(10)), Channel: "usdt", Account: "a2", Status: constants.AffiliateWithdrawStatusPendingReview}
	if err := db.Create(&req1).Error; err != nil {
		t.Fatalf("create req1: %v", err)
	}
	if err := db.Create(&req2).Error; err != nil {
		t.Fatalf("create req2: %v", err)
	}
	for _, c := range []affiliatedomain.Commission{
		{AffiliateProfileID: profile.ID, OrderID: 1, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)), DeferredRefundDeduct: money.FromDecimal(decimal.RequireFromString("3.50")), WithdrawRequestID: &req1.ID, Status: constants.AffiliateCommissionStatusAvailable},
		{AffiliateProfileID: profile.ID, OrderID: 2, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)), DeferredRefundDeduct: money.FromDecimal(decimal.RequireFromString("4.00")), WithdrawRequestID: &req1.ID, Status: constants.AffiliateCommissionStatusAvailable},
		{AffiliateProfileID: profile.ID, OrderID: 3, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)), DeferredRefundDeduct: money.FromDecimal(decimal.Zero), WithdrawRequestID: &req2.ID, Status: constants.AffiliateCommissionStatusAvailable},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed commission: %v", err)
		}
	}
	sums, err := store.SumDeferredRefundDeductByWithdrawIDs([]uint{req1.ID, req2.ID})
	if err != nil {
		t.Fatalf("SumDeferredRefundDeductByWithdrawIDs: %v", err)
	}
	if sums[req1.ID].StringFixed(2) != "7.50" || sums[req2.ID].StringFixed(2) != "0.00" {
		t.Fatalf("unexpected deferred sums: %+v", sums)
	}
}

func TestStoreProfileConfigTriStateAndActiveUsage(t *testing.T) {
	store, db := openTestStore(t)
	user := userdomain.User{Email: "config-store@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	profile := createTestProfile(t, store, user.ID, "CFGSTORE")
	rate := money.FromDecimal(decimal.RequireFromString("12.00"))
	orderCap := money.FromDecimal(decimal.RequireFromString("30.00"))
	cumCap := money.FromDecimal(decimal.RequireFromString("50.00"))
	if err := store.UpdateProfileConfig(profile.ID, affiliatecontract.ProfileConfigUpdate{
		SetCommissionRatePercent:    true,
		CommissionRatePercent:       &rate,
		SetCommissionCapAmount:      true,
		CommissionCapAmount:         &cumCap,
		SetOrderCommissionCapAmount: true,
		OrderCommissionCapAmount:    &orderCap,
		SetRateNote:                 true,
		RateNote:                    "VIP partner",
	}, time.Now()); err != nil {
		t.Fatalf("UpdateProfileConfig set: %v", err)
	}
	got, err := store.GetProfileByID(profile.ID)
	if err != nil || got == nil {
		t.Fatalf("GetProfileByID: %+v err=%v", got, err)
	}
	if got.CommissionRatePercent == nil || got.CommissionRatePercent.String() != "12.00" ||
		got.CommissionCapAmount == nil || got.CommissionCapAmount.String() != "50.00" ||
		got.OrderCommissionCapAmount == nil || got.OrderCommissionCapAmount.String() != "30.00" ||
		got.RateNote != "VIP partner" {
		t.Fatalf("unexpected profile after set: %+v", got)
	}

	if err := store.UpdateProfileConfig(profile.ID, affiliatecontract.ProfileConfigUpdate{
		SetCommissionRatePercent: true,
		CommissionRatePercent:    nil,
	}, time.Now()); err != nil {
		t.Fatalf("UpdateProfileConfig clear rate: %v", err)
	}
	got, _ = store.GetProfileByID(profile.ID)
	if got.CommissionRatePercent != nil || got.CommissionCapAmount == nil || got.CommissionCapAmount.String() != "50.00" || got.RateNote != "VIP partner" {
		t.Fatalf("clearing rate must not clobber untouched fields: %+v", got)
	}

	for _, c := range []affiliatedomain.Commission{
		{AffiliateProfileID: profile.ID, OrderID: 1, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(20)), DeferredRefundDeduct: money.FromDecimal(decimal.NewFromInt(5)), Status: constants.AffiliateCommissionStatusAvailable},
		{AffiliateProfileID: profile.ID, OrderID: 2, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(15)), Status: constants.AffiliateCommissionStatusWithdrawn},
		{AffiliateProfileID: profile.ID, OrderID: 3, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)), Status: constants.AffiliateCommissionStatusRejected},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed commission: %v", err)
		}
	}
	usage, err := store.SumActiveCommissionUsageByProfile(profile.ID)
	if err != nil {
		t.Fatalf("SumActiveCommissionUsageByProfile: %v", err)
	}
	if usage.StringFixed(2) != "30.00" {
		t.Fatalf("expected active usage 30.00, got %s", usage.StringFixed(2))
	}
}

func TestStoreReferralCRUDAndScopedList(t *testing.T) {
	store, db := openTestStore(t)
	if err := db.AutoMigrate(&affiliatedomain.Referral{}); err != nil {
		t.Fatalf("migrate referral: %v", err)
	}
	uP1 := userdomain.User{Email: "p1@example.com", PasswordHash: "x", Status: constants.UserStatusActive}
	uP2 := userdomain.User{Email: "p2@example.com", PasswordHash: "x", Status: constants.UserStatusActive}
	uC1 := userdomain.User{Email: "cust1@example.com", PasswordHash: "x", DisplayName: "Cust One", Status: constants.UserStatusActive}
	uC2 := userdomain.User{Email: "cust2@example.com", PasswordHash: "x", DisplayName: "Cust Two", Status: constants.UserStatusActive}
	for _, u := range []*userdomain.User{&uP1, &uP2, &uC1, &uC2} {
		_ = db.Create(u).Error
	}
	p1 := createTestProfile(t, store, uP1.ID, "REFP1")
	p2 := createTestProfile(t, store, uP2.ID, "REFP2")

	inserted, err := store.CreateReferralIfAbsent(&affiliatedomain.Referral{
		AffiliateProfileID: p1.ID, ReferredUserID: uC1.ID, AffiliateCode: p1.AffiliateCode, Source: affiliatedomain.ReferralSourceRegister, CreatedAt: time.Now().Add(-time.Hour),
	})
	if err != nil || !inserted {
		t.Fatalf("first insert failed: inserted=%v err=%v", inserted, err)
	}
	inserted2, err := store.CreateReferralIfAbsent(&affiliatedomain.Referral{
		AffiliateProfileID: p2.ID, ReferredUserID: uC1.ID, AffiliateCode: p2.AffiliateCode, Source: affiliatedomain.ReferralSourceRegister, CreatedAt: time.Now(),
	})
	if err != nil || inserted2 {
		t.Fatalf("duplicate insert must be no-op: inserted=%v err=%v", inserted2, err)
	}
	_, _ = store.CreateReferralIfAbsent(&affiliatedomain.Referral{
		AffiliateProfileID: p1.ID, ReferredUserID: uC2.ID, AffiliateCode: p1.AffiliateCode, Source: affiliatedomain.ReferralSourceRegister, CreatedAt: time.Now(),
	})

	o1 := orderdomain.Order{OrderNo: "REF-O1", UserID: uC1.ID, Status: constants.OrderStatusPaid, Currency: "CNY", AffiliateProfileID: &p1.ID}
	o2 := orderdomain.Order{OrderNo: "REF-O2", UserID: uC1.ID, Status: constants.OrderStatusPaid, Currency: "CNY", AffiliateProfileID: &p2.ID}
	_ = db.Create(&o1).Error
	_ = db.Create(&o2).Error
	_ = store.CreateCommission(&affiliatedomain.Commission{AffiliateProfileID: p1.ID, OrderID: o1.ID, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(12)), Status: constants.AffiliateCommissionStatusAvailable})
	_ = store.CreateCommission(&affiliatedomain.Commission{AffiliateProfileID: p2.ID, OrderID: o2.ID, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(99)), Status: constants.AffiliateCommissionStatusAvailable})

	allRows, totalAll, err := store.ListReferralsByProfile(affiliatecontract.ReferralListFilter{AffiliateProfileID: p1.ID, Page: 1, PageSize: 20})
	if err != nil || totalAll != 2 || len(allRows) != 2 {
		t.Fatalf("list all: total=%d rows=%d err=%v", totalAll, len(allRows), err)
	}
	convRows, totalConv, err := store.ListReferralsByProfile(affiliatecontract.ReferralListFilter{AffiliateProfileID: p1.ID, Status: "converted", Page: 1, PageSize: 20})
	if err != nil || totalConv != 1 || len(convRows) != 1 || convRows[0].ValidOrderCount != 1 || convRows[0].TotalCommission.StringFixed(2) != "12.00" {
		t.Fatalf("list converted must isolate p1 commission=12.00: total=%d rows=%+v err=%v", totalConv, convRows, err)
	}
	unconvRows, totalUnconv, err := store.ListReferralsByProfile(affiliatecontract.ReferralListFilter{AffiliateProfileID: p1.ID, Status: "unconverted", Page: 1, PageSize: 20})
	if err != nil || totalUnconv != 1 || len(unconvRows) != 1 || unconvRows[0].Referral.ReferredUserID != uC2.ID {
		t.Fatalf("list unconverted: total=%d rows=%+v err=%v", totalUnconv, unconvRows, err)
	}

	if err := store.UpsertReferral(&affiliatedomain.Referral{AffiliateProfileID: p2.ID, ReferredUserID: uC2.ID, AffiliateCode: p2.AffiliateCode, Source: affiliatedomain.ReferralSourceAdminBind, CreatedAt: time.Now()}); err != nil {
		t.Fatalf("UpsertReferral: %v", err)
	}
	gotRef, _ := store.GetReferralByReferredUserID(uC2.ID)
	if gotRef == nil || gotRef.AffiliateProfileID != p2.ID || gotRef.Source != affiliatedomain.ReferralSourceAdminBind {
		t.Fatalf("unexpected ref after upsert: %+v", gotRef)
	}
	if err := store.DeleteReferralByReferredUserID(uC2.ID); err != nil {
		t.Fatalf("DeleteReferralByReferredUserID: %v", err)
	}
	if gone, _ := store.GetReferralByReferredUserID(uC2.ID); gone != nil {
		t.Fatalf("expected hard-deleted referral to be nil, got %+v", gone)
	}
}

func TestStoreKeywordSearchExcludesSoftDeletedUsersAndProfiles(t *testing.T) {
	store, db := openTestStore(t)
	user := &userdomain.User{Email: "ghost-promoter@example.com", DisplayName: "GhostPromoter", PasswordHash: "x", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	profile := createTestProfile(t, store, user.ID, "GHOSTCODE9")
	order := &orderdomain.Order{OrderNo: "GHOST-ORD-1", Status: constants.OrderStatusPaid, Currency: "USD"}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	if err := store.CreateCommission(&affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		Status:             constants.AffiliateCommissionStatusAvailable,
	}); err != nil {
		t.Fatalf("create commission: %v", err)
	}
	if err := store.CreateWithdraw(&affiliatedomain.WithdrawRequest{
		AffiliateProfileID: profile.ID,
		Amount:             money.FromDecimal(decimal.NewFromInt(10)),
		Channel:            "usdt",
		Account:            "TRC-ACTIVE",
		Status:             constants.AffiliateWithdrawStatusPendingReview,
	}); err != nil {
		t.Fatalf("create withdraw: %v", err)
	}

	deletedAt := time.Now()
	if err := db.Model(user).Update("deleted_at", &deletedAt).Error; err != nil {
		t.Fatalf("soft delete user: %v", err)
	}

	if rows, total, err := store.ListProfiles(affiliatecontract.ProfileListFilter{Keyword: "ghost-promoter", Page: 1, PageSize: 20}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("ListProfiles matched soft-deleted user email: total=%d rows=%d err=%v", total, len(rows), err)
	}
	if rows, total, err := store.ListCommissions(affiliatecontract.CommissionListFilter{Keyword: "ghost-promoter", Page: 1, PageSize: 20}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("ListCommissions matched soft-deleted user email: total=%d rows=%d err=%v", total, len(rows), err)
	}
	if rows, total, err := store.ListWithdraws(affiliatecontract.WithdrawListFilter{Keyword: "ghost-promoter", Page: 1, PageSize: 20}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("ListWithdraws matched soft-deleted user email: total=%d rows=%d err=%v", total, len(rows), err)
	}

	if err := db.Model(profile).Update("deleted_at", &deletedAt).Error; err != nil {
		t.Fatalf("soft delete profile: %v", err)
	}
	if rows, total, err := store.ListCommissions(affiliatecontract.CommissionListFilter{Keyword: "GHOSTCODE9", Page: 1, PageSize: 20}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("ListCommissions matched soft-deleted profile code: total=%d rows=%d err=%v", total, len(rows), err)
	}
	if rows, total, err := store.ListWithdraws(affiliatecontract.WithdrawListFilter{Keyword: "GHOSTCODE9", Page: 1, PageSize: 20}); err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("ListWithdraws matched soft-deleted profile code: total=%d rows=%d err=%v", total, len(rows), err)
	}
}
