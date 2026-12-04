package integrationtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/authz"
	"github.com/dujiao-next/internal/bootstrap/database/migrations"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	affiliatetransport "github.com/dujiao-next/internal/modules/affiliate/transport/http"
	auditlogapp "github.com/dujiao-next/internal/modules/auditlog/application"
	auditlogdomain "github.com/dujiao-next/internal/modules/auditlog/domain"
	auditlogstore "github.com/dujiao-next/internal/modules/auditlog/infrastructure/gormstore"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/testkit/memorysettings"

	"github.com/dujiao-next/internal/constants"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestResolveOrderAffiliateSnapshotPreferLatestVisitorClick(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)

	promoterA := createAffiliateTestUser(t, db, "affiliate-a@example.com")
	promoterB := createAffiliateTestUser(t, db, "affiliate-b@example.com")
	profileA := createAffiliateTestProfile(t, db, promoterA.ID, "AFFA0001", constants.AffiliateProfileStatusActive)
	profileB := createAffiliateTestProfile(t, db, promoterB.ID, "AFFB0002", constants.AffiliateProfileStatusActive)

	visitorKey := "visitor-key-priority"
	now := time.Now()
	createAffiliateTestClick(t, db, profileA.ID, visitorKey, now.Add(-2*time.Hour))
	createAffiliateTestClick(t, db, profileB.ID, visitorKey, now.Add(-1*time.Hour))

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(0, profileA.AffiliateCode, visitorKey, "")
	if err != nil {
		t.Fatalf("resolve snapshot failed: %v", err)
	}
	if profileID == nil || *profileID != profileB.ID {
		t.Fatalf("expected latest clicked profile %d, got %+v", profileB.ID, profileID)
	}
	if code != profileB.AffiliateCode {
		t.Fatalf("expected latest clicked code %s, got %s", profileB.AffiliateCode, code)
	}
}

func TestResolveOrderAffiliateSnapshotFallbackToCodeWhenNoVisitorClick(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)

	promoter := createAffiliateTestUser(t, db, "affiliate-fallback@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "AFFF0003", constants.AffiliateProfileStatusActive)

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(0, profile.AffiliateCode, "visitor-key-not-found", "")
	if err != nil {
		t.Fatalf("resolve snapshot failed: %v", err)
	}
	if profileID == nil || *profileID != profile.ID {
		t.Fatalf("expected fallback profile %d, got %+v", profile.ID, profileID)
	}
	if code != profile.AffiliateCode {
		t.Fatalf("expected fallback code %s, got %s", profile.AffiliateCode, code)
	}
}

func TestResolveOrderAffiliateSnapshotRejectSelfByVisitorClick(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)

	promoter := createAffiliateTestUser(t, db, "affiliate-self@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "AFFS0004", constants.AffiliateProfileStatusActive)
	createAffiliateTestClick(t, db, profile.ID, "visitor-key-self", time.Now().Add(-10*time.Minute))

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(promoter.ID, "AFFF9999", "visitor-key-self", "")
	if err != nil {
		t.Fatalf("resolve snapshot failed: %v", err)
	}
	if profileID != nil || code != "" {
		t.Fatalf("expected self-order attribution ignored, got profile=%+v code=%q", profileID, code)
	}
}

func TestUpdateAffiliateProfileStatus(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)

	user := createAffiliateTestUser(t, db, "affiliate-status@example.com")
	profile := createAffiliateTestProfile(t, db, user.ID, "AFFST001", constants.AffiliateProfileStatusActive)

	disabled, err := svc.UpdateAffiliateProfileStatus(profile.ID, constants.AffiliateProfileStatusDisabled)
	if err != nil {
		t.Fatalf("disable profile failed: %v", err)
	}
	if disabled == nil || disabled.Status != constants.AffiliateProfileStatusDisabled {
		t.Fatalf("expected disabled status, got %+v", disabled)
	}

	enabled, err := svc.UpdateAffiliateProfileStatus(profile.ID, constants.AffiliateProfileStatusActive)
	if err != nil {
		t.Fatalf("enable profile failed: %v", err)
	}
	if enabled == nil || enabled.Status != constants.AffiliateProfileStatusActive {
		t.Fatalf("expected active status, got %+v", enabled)
	}
}

func TestBatchUpdateAffiliateProfileStatus(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)

	userA := createAffiliateTestUser(t, db, "affiliate-batch-a@example.com")
	userB := createAffiliateTestUser(t, db, "affiliate-batch-b@example.com")
	profileA := createAffiliateTestProfile(t, db, userA.ID, "AFFBT001", constants.AffiliateProfileStatusActive)
	profileB := createAffiliateTestProfile(t, db, userB.ID, "AFFBT002", constants.AffiliateProfileStatusActive)

	updated, err := svc.BatchUpdateAffiliateProfileStatus([]uint{profileA.ID, profileB.ID}, constants.AffiliateProfileStatusDisabled)
	if err != nil {
		t.Fatalf("batch disable failed: %v", err)
	}
	if updated != 2 {
		t.Fatalf("expected updated 2, got %d", updated)
	}

	reloadedA, err := store.GetProfileByID(profileA.ID)
	if err != nil || reloadedA == nil {
		t.Fatalf("reload profileA failed: %v", err)
	}
	reloadedB, err := store.GetProfileByID(profileB.ID)
	if err != nil || reloadedB == nil {
		t.Fatalf("reload profileB failed: %v", err)
	}
	if reloadedA.Status != constants.AffiliateProfileStatusDisabled || reloadedB.Status != constants.AffiliateProfileStatusDisabled {
		t.Fatalf("unexpected statuses after batch disable: %s, %s", reloadedA.Status, reloadedB.Status)
	}
}

// 看板必须带出推广账号状态，前台据此隐藏停用账号的推广入口。
func TestGetUserDashboardExposesProfileStatus(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&affiliatedomain.Commission{}, &affiliatedomain.Click{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, status := range []string{constants.AffiliateProfileStatusActive, constants.AffiliateProfileStatusDisabled} {
		user := createAffiliateTestUser(t, db, status+"@example.com")
		createAffiliateTestProfile(t, db, user.ID, "ST"+status[:3], status)
		dashboard, err := svc.GetUserDashboard(user.ID)
		if err != nil {
			t.Fatalf("GetUserDashboard(%s): %v", status, err)
		}
		if !dashboard.Opened || dashboard.Status != status {
			t.Fatalf("status %s: opened=%v status=%q", status, dashboard.Opened, dashboard.Status)
		}
	}
}

// 停用的推广账号不能提现，且不能因此冻结或消耗已有的可提现佣金；启用账号作为对照必须成功。
func TestApplyWithdrawRejectsDisabledProfile(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	seed := func(email, code, status string, orderID uint) (userID uint, commissionID uint) {
		user := createAffiliateTestUser(t, db, email)
		profile := createAffiliateTestProfile(t, db, user.ID, code, status)
		commission := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID, OrderID: orderID, CommissionType: constants.AffiliateCommissionTypeOrder,
			CommissionAmount: money.FromDecimal(decimal.NewFromInt(50)),
			Status:           constants.AffiliateCommissionStatusAvailable,
		}
		if err := db.Create(&commission).Error; err != nil {
			t.Fatalf("seed commission: %v", err)
		}
		return user.ID, commission.ID
	}
	input := affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(10), Channel: "usdt", Account: "acct"}

	disabledUser, disabledCommission := seed("disabled-w@example.com", "WDDIS001", constants.AffiliateProfileStatusDisabled, 1)
	if _, err := svc.ApplyWithdraw(disabledUser, input); !errors.Is(err, affiliateapp.ErrNotOpened) {
		t.Fatalf("disabled profile withdraw: err=%v, want ErrNotOpened", err)
	}
	var locked affiliatedomain.Commission
	if err := db.First(&locked, disabledCommission).Error; err != nil {
		t.Fatalf("reload commission: %v", err)
	}
	if locked.WithdrawRequestID != nil || locked.Status != constants.AffiliateCommissionStatusAvailable || locked.CommissionAmount.String() != "50.00" {
		t.Fatalf("disabled withdraw must leave commission untouched: %+v", locked)
	}
	var requests int64
	if err := db.Model(&affiliatedomain.WithdrawRequest{}).Count(&requests).Error; err != nil || requests != 0 {
		t.Fatalf("disabled withdraw created %d requests (err=%v)", requests, err)
	}

	activeUser, _ := seed("active-w@example.com", "WDACT001", constants.AffiliateProfileStatusActive, 2)
	if _, err := svc.ApplyWithdraw(activeUser, input); err != nil {
		t.Fatalf("active profile withdraw should succeed: %v", err)
	}
}

func setupAffiliateServiceTest(t *testing.T) (*affiliateapp.Service, *gorm.DB, affiliatecontract.Store) {
	t.Helper()

	dsn := fmt.Sprintf("file:affiliate_service_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&userdomain.User{}, &affiliatedomain.Profile{}, &affiliatedomain.Click{}, &affiliatedomain.Referral{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	settingRepo := memorysettings.New()
	settingSvc := settingsapp.NewService(settingRepo)
	if _, err := settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled:        true,
		CommissionRate: 20,
	}); err != nil {
		t.Fatalf("init affiliate setting failed: %v", err)
	}

	affiliateRepo := affiliategormstore.New(db)
	return affiliateapp.NewService(affiliateRepo, userstore.New(db), nil, nil, nil, settingSvc), db, affiliateRepo
}

func createAffiliateTestUser(t *testing.T, db *gorm.DB, email string) userdomain.User {
	t.Helper()

	row := userdomain.User{
		Email:        email,
		PasswordHash: "hash",
		DisplayName:  "tester",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	return row
}

func createAffiliateTestProfile(t *testing.T, db *gorm.DB, userID uint, code, status string) affiliatedomain.Profile {
	t.Helper()

	row := affiliatedomain.Profile{
		UserID:        userID,
		AffiliateCode: code,
		Status:        status,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create affiliate profile failed: %v", err)
	}
	return row
}

func createAffiliateTestClick(t *testing.T, db *gorm.DB, profileID uint, visitorKey string, createdAt time.Time) {
	t.Helper()

	row := affiliatedomain.Click{
		AffiliateProfileID: profileID,
		VisitorKey:         visitorKey,
		LandingPath:        "/",
		CreatedAt:          createdAt,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create affiliate click failed: %v", err)
	}
}

func openPostgresTestSchema(t *testing.T, prefix string) (*gorm.DB, func()) {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN is not set")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_POSTGRES_DSN: %v", err)
	}
	dbName := strings.TrimPrefix(parsed.Path, "/")
	if !strings.HasSuffix(dbName, "_test") && !strings.HasSuffix(dbName, "-test") {
		t.Fatalf("refuse to run against non-test database %q", dbName)
	}

	adminDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("connect admin postgres: %v", err)
	}
	schema := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema %s: %v", schema, err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	schemaDSN := dsn + sep + "search_path=" + schema
	db, err := gorm.Open(postgres.Open(schemaDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		t.Fatalf("connect schema %s: %v", schema, err)
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
		_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		if sqlDB, err := adminDB.DB(); err == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
	}
	t.Cleanup(cleanup)
	return db, cleanup
}

func TestPR01AutoMigrateBaselineBenchmark(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("set RUN_AFFILIATE_PERF=1 to run perf measurement")
	}
	prevDB := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prevDB })

	durations := make([]time.Duration, 0, 5)
	for i := 0; i < 5; i++ {
		db, cleanup := openPostgresTestSchema(t, fmt.Sprintf("pr01_base_%d", i))
		gormdb.DB = db
		start := time.Now()
		if err := migrations.AutoMigrate(); err != nil {
			t.Fatalf("AutoMigrate run %d: %v", i, err)
		}
		durations = append(durations, time.Since(start))
		cleanup()
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	t.Logf("AutoMigrate empty schema (5 runs): median=%v min=%v max=%v", durations[2], durations[0], durations[4])
}

func TestPR01CommissionSnapshotRoundTripPrecision(t *testing.T) {
	runCase := func(t *testing.T, db *gorm.DB) {
		if err := db.AutoMigrate(&userdomain.User{}, &orderdomain.Order{}, &affiliatedomain.Profile{}, &affiliatedomain.Commission{}); err != nil {
			t.Fatalf("migrate commission: %v", err)
		}
		user := createAffiliateTestUser(t, db, "pr01-snap-rt@example.com")
		profile := createAffiliateTestProfile(t, db, user.ID, "PR01RT01", constants.AffiliateProfileStatusActive)
		order := orderdomain.Order{
			OrderNo:     fmt.Sprintf("ORD-RT-%d", time.Now().UnixNano()),
			Status:      constants.OrderStatusPaid,
			Currency:    "CNY",
			TotalAmount: money.FromDecimal(decimal.RequireFromString("999.99")),
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("create order: %v", err)
		}
		huge, err := decimal.NewFromString("10000000000000001.13")
		if err != nil {
			t.Fatalf("parse decimal: %v", err)
		}
		snap := &affiliatedomain.CommissionSnapshot{
			BaselineRootRefunded: money.FromDecimal(decimal.RequireFromString("12.34")),
			InitialCommission:    money.FromDecimal(huge),
			UncappedTotal:        money.FromDecimal(huge),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.RequireFromString("999.99")),
					BaseAmount:  money.FromDecimal(decimal.RequireFromString("888.88")),
					RatePercent: money.FromDecimal(decimal.RequireFromString("12.50")),
					Commission:  money.FromDecimal(huge),
				},
			},
		}
		withSnap := affiliatedomain.Commission{
			AffiliateProfileID:   profile.ID,
			OrderID:              order.ID,
			CommissionType:       constants.AffiliateCommissionTypeOrder,
			BaseAmount:           money.FromDecimal(decimal.RequireFromString("888.88")),
			RatePercent:          money.FromDecimal(decimal.RequireFromString("12.50")),
			CommissionAmount:     money.FromDecimal(decimal.RequireFromString("111.11")),
			DeferredRefundDeduct: money.FromDecimal(decimal.RequireFromString("5.55")),
			RateSource:           "product",
			CommissionSnapshot:   snap,
			Status:               constants.AffiliateCommissionStatusAvailable,
		}
		if err := db.Create(&withSnap).Error; err != nil {
			t.Fatalf("create with snapshot: %v", err)
		}
		withoutSnap := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     "sp0123456789ab",
			BaseAmount:         money.FromDecimal(decimal.RequireFromString("100.00")),
			RatePercent:        money.FromDecimal(decimal.RequireFromString("10.00")),
			CommissionAmount:   money.FromDecimal(decimal.RequireFromString("10.00")),
			Status:             constants.AffiliateCommissionStatusAvailable,
		}
		if err := db.Create(&withoutSnap).Error; err != nil {
			t.Fatalf("create without snapshot: %v", err)
		}

		var gotWith affiliatedomain.Commission
		if err := db.First(&gotWith, withSnap.ID).Error; err != nil {
			t.Fatalf("reload with snapshot: %v", err)
		}
		if gotWith.CommissionSnapshot == nil {
			t.Fatalf("expected non-nil snapshot")
		}
		if gotWith.CommissionSnapshot.InitialCommission.String() != "10000000000000001.13" {
			t.Fatalf("precision lost: got %s", gotWith.CommissionSnapshot.InitialCommission.String())
		}
		if gotWith.CommissionSnapshot.BaselineRootRefunded.String() != "12.34" {
			t.Fatalf("baseline mismatch: got %s", gotWith.CommissionSnapshot.BaselineRootRefunded.String())
		}
		if len(gotWith.CommissionSnapshot.Items) != 1 || gotWith.CommissionSnapshot.Items[0].Commission.String() != "10000000000000001.13" {
			t.Fatalf("snapshot items mismatch: %+v", gotWith.CommissionSnapshot.Items)
		}
		if gotWith.DeferredRefundDeduct.String() != "5.55" || gotWith.RateSource != "product" {
			t.Fatalf("new columns mismatch: deduct=%s rate_source=%q", gotWith.DeferredRefundDeduct.String(), gotWith.RateSource)
		}

		var gotWithout affiliatedomain.Commission
		if err := db.First(&gotWithout, withoutSnap.ID).Error; err != nil {
			t.Fatalf("reload without snapshot: %v", err)
		}
		if gotWithout.CommissionSnapshot != nil {
			t.Fatalf("expected nil snapshot on split row, got %+v", gotWithout.CommissionSnapshot)
		}
	}

	t.Run("sqlite", func(t *testing.T) {
		dsn := fmt.Sprintf("file:pr01_snap_rt_%d?mode=memory&cache=shared", time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		runCase(t, db)
	})
	if strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN")) != "" {
		t.Run("postgres", func(t *testing.T) {
			db, _ := openPostgresTestSchema(t, "pr01_snap_rt")
			runCase(t, db)
		})
	}
}

func TestPR01ApplyWithdrawSplitsBaseAmountAndClearsSnapshot(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	user := createAffiliateTestUser(t, db, "pr01-split@example.com")
	profile := createAffiliateTestProfile(t, db, user.ID, "PR01SPLT", constants.AffiliateProfileStatusActive)
	origSnap := &affiliatedomain.CommissionSnapshot{
		InitialCommission: money.FromDecimal(decimal.RequireFromString("30.00")),
		UncappedTotal:     money.FromDecimal(decimal.RequireFromString("30.00")),
		Items: []affiliatedomain.CommissionSnapshotItem{
			{
				OrderID:     99,
				OrderTotal:  money.FromDecimal(decimal.RequireFromString("100.00")),
				BaseAmount:  money.FromDecimal(decimal.RequireFromString("100.00")),
				RatePercent: money.FromDecimal(decimal.RequireFromString("30.00")),
				Commission:  money.FromDecimal(decimal.RequireFromString("30.00")),
			},
		},
	}
	orig := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            99,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.RequireFromString("100.00")),
		RatePercent:        money.FromDecimal(decimal.RequireFromString("30.00")),
		CommissionAmount:   money.FromDecimal(decimal.RequireFromString("30.00")),
		CommissionSnapshot: origSnap,
		RateSource:         "global",
		Status:             constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&orig).Error; err != nil {
		t.Fatalf("seed commission: %v", err)
	}

	req, err := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{
		Amount:  decimal.RequireFromString("10.00"),
		Channel: "usdt",
		Account: "TRC20-ADDR",
	})
	if err != nil {
		t.Fatalf("ApplyWithdraw failed: %v", err)
	}
	if req == nil || req.Amount.String() != "10.00" {
		t.Fatalf("unexpected withdraw req: %+v", req)
	}

	var rows []affiliatedomain.Commission
	if err := db.Where("order_id = ?", 99).Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("load rows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected 2 commission rows after split, got %d", len(rows))
	}
	boundRow, splitRow := rows[0], rows[1]
	if boundRow.CommissionAmount.String() != "10.00" || splitRow.CommissionAmount.String() != "20.00" {
		t.Fatalf("commission amounts mismatch: bound=%s split=%s", boundRow.CommissionAmount.String(), splitRow.CommissionAmount.String())
	}
	if boundRow.BaseAmount.String() != "33.33" || splitRow.BaseAmount.String() != "66.67" {
		t.Fatalf("base amounts mismatch: bound=%s split=%s (want 33.33 and 66.67)", boundRow.BaseAmount.String(), splitRow.BaseAmount.String())
	}
	if boundRow.BaseAmount.Decimal.Add(splitRow.BaseAmount.Decimal).StringFixed(2) != "100.00" {
		t.Fatalf("sum of split base amounts does not equal original 100.00")
	}
	if boundRow.CommissionSnapshot == nil || boundRow.CommissionSnapshot.InitialCommission.String() != "30.00" {
		t.Fatalf("original row lost snapshot: %+v", boundRow.CommissionSnapshot)
	}
	if splitRow.CommissionSnapshot != nil {
		t.Fatalf("split row must have nil snapshot, got %+v", splitRow.CommissionSnapshot)
	}
	splitTypePattern := regexp.MustCompile(`^sp[0-9a-f]{12}$`)
	if !splitTypePattern.MatchString(splitRow.CommissionType) {
		t.Fatalf("split commission_type %q does not match ^sp[0-9a-f]{12}$", splitRow.CommissionType)
	}
}

func TestPR01SnapshotBackfillMigrationIdempotent(t *testing.T) {
	runCase := func(t *testing.T, db *gorm.DB) {
		prevDB := gormdb.DB
		gormdb.DB = db
		t.Cleanup(func() { gormdb.DB = prevDB })

		if err := migrations.AutoMigrate(); err != nil {
			t.Fatalf("initial AutoMigrate: %v", err)
		}
		if err := db.Where("key = ?", "migration/affiliate_commission_snapshot_backfill_v1").Delete(&settingsstore.SettingRecord{}).Error; err != nil {
			t.Fatalf("clear migration marker: %v", err)
		}

		order := orderdomain.Order{
			OrderNo:        fmt.Sprintf("ORD-PR01-%d", time.Now().UnixNano()),
			Status:         constants.OrderStatusPartiallyRefunded,
			Currency:       "CNY",
			TotalAmount:    money.FromDecimal(decimal.RequireFromString("200.00")),
			RefundedAmount: money.FromDecimal(decimal.RequireFromString("50.00")),
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("create order: %v", err)
		}
		user := createAffiliateTestUser(t, db, fmt.Sprintf("pr01-mig-%d@example.com", time.Now().UnixNano()))
		profile := createAffiliateTestProfile(t, db, user.ID, "PR01MIG1", constants.AffiliateProfileStatusActive)

		origRow := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     constants.AffiliateCommissionTypeOrder,
			BaseAmount:         money.FromDecimal(decimal.RequireFromString("120.00")),
			RatePercent:        money.FromDecimal(decimal.RequireFromString("10.00")),
			CommissionAmount:   money.FromDecimal(decimal.RequireFromString("12.00")),
			Status:             constants.AffiliateCommissionStatusAvailable,
		}
		splitRow := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     "sp112233445566",
			BaseAmount:         money.FromDecimal(decimal.RequireFromString("30.00")),
			RatePercent:        money.FromDecimal(decimal.RequireFromString("10.00")),
			CommissionAmount:   money.FromDecimal(decimal.RequireFromString("3.00")),
			Status:             constants.AffiliateCommissionStatusAvailable,
		}
		rejectedRow := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     "spabcdef012345",
			BaseAmount:         money.FromDecimal(decimal.RequireFromString("50.00")),
			RatePercent:        money.FromDecimal(decimal.RequireFromString("10.00")),
			CommissionAmount:   money.FromDecimal(decimal.RequireFromString("5.00")),
			Status:             constants.AffiliateCommissionStatusRejected,
		}
		for _, row := range []*affiliatedomain.Commission{&origRow, &splitRow, &rejectedRow} {
			if err := db.Create(row).Error; err != nil {
				t.Fatalf("seed commission %s: %v", row.CommissionType, err)
			}
		}

		if err := migrations.AutoMigrate(); err != nil {
			t.Fatalf("backfill AutoMigrate: %v", err)
		}

		var gotOrig, gotSplit affiliatedomain.Commission
		if err := db.First(&gotOrig, origRow.ID).Error; err != nil {
			t.Fatalf("reload orig: %v", err)
		}
		if err := db.First(&gotSplit, splitRow.ID).Error; err != nil {
			t.Fatalf("reload split: %v", err)
		}
		if gotOrig.CommissionSnapshot == nil {
			t.Fatalf("expected backfilled snapshot on original row")
		}
		snap := gotOrig.CommissionSnapshot
		if snap.BaselineRootRefunded.String() != "50.00" {
			t.Fatalf("BaselineRootRefunded=%s, want 50.00", snap.BaselineRootRefunded.String())
		}
		if snap.InitialCommission.String() != "15.00" || snap.UncappedTotal.String() != "15.00" {
			t.Fatalf("Initial=%s Uncapped=%s, want 15.00", snap.InitialCommission.String(), snap.UncappedTotal.String())
		}
		if len(snap.Items) != 1 || snap.Items[0].OrderID != order.ID || snap.Items[0].OrderTotal.String() != "150.00" || snap.Items[0].Commission.String() != "15.00" {
			t.Fatalf("unexpected snapshot items: %+v", snap.Items)
		}
		if gotSplit.CommissionSnapshot != nil {
			t.Fatalf("split row must stay nil snapshot, got %+v", gotSplit.CommissionSnapshot)
		}

		if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Update("refunded_amount", money.FromDecimal(decimal.RequireFromString("100.00"))).Error; err != nil {
			t.Fatalf("update order refunded: %v", err)
		}
		if err := migrations.AutoMigrate(); err != nil {
			t.Fatalf("second AutoMigrate: %v", err)
		}
		var afterSecond affiliatedomain.Commission
		if err := db.First(&afterSecond, origRow.ID).Error; err != nil {
			t.Fatalf("reload after second migrate: %v", err)
		}
		if afterSecond.CommissionSnapshot == nil || afterSecond.CommissionSnapshot.BaselineRootRefunded.String() != "50.00" {
			t.Fatalf("idempotency broken: snapshot changed to %+v", afterSecond.CommissionSnapshot)
		}
	}

	t.Run("sqlite", func(t *testing.T) {
		dsn := fmt.Sprintf("file:pr01_mig_%d?mode=memory&cache=shared", time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		runCase(t, db)
	})
	if strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN")) != "" {
		t.Run("postgres", func(t *testing.T) {
			db, _ := openPostgresTestSchema(t, "pr01_mig")
			runCase(t, db)
		})
	}
}

func TestPR01SnapshotBackfillMigration5000RowsPerf(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("set RUN_AFFILIATE_PERF=1 to run 5000-row migration perf test")
	}
	prevDB := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prevDB })

	const rowCount = 5000
	durations := make([]time.Duration, 0, 5)
	var maxHeapDeltaBytes uint64

	for run := 0; run < 5; run++ {
		db, cleanup := openPostgresTestSchema(t, fmt.Sprintf("pr01_perf_%d", run))
		gormdb.DB = db
		if err := migrations.AutoMigrate(); err != nil {
			t.Fatalf("setup AutoMigrate: %v", err)
		}
		user := createAffiliateTestUser(t, db, fmt.Sprintf("perf-%d@example.com", run))
		profile := createAffiliateTestProfile(t, db, user.ID, fmt.Sprintf("PRF%05d", run), constants.AffiliateProfileStatusActive)

		orders := make([]orderdomain.Order, rowCount)
		for i := 0; i < rowCount; i++ {
			orders[i] = orderdomain.Order{
				OrderNo:        fmt.Sprintf("PERF-%d-%05d", run, i),
				Status:         constants.OrderStatusPaid,
				Currency:       "CNY",
				TotalAmount:    money.FromDecimal(decimal.RequireFromString("100.00")),
				RefundedAmount: money.FromDecimal(decimal.RequireFromString("20.00")),
			}
		}
		if err := db.CreateInBatches(&orders, 500).Error; err != nil {
			t.Fatalf("seed 5000 orders: %v", err)
		}
		commissions := make([]affiliatedomain.Commission, rowCount)
		for i := 0; i < rowCount; i++ {
			commissions[i] = affiliatedomain.Commission{
				AffiliateProfileID: profile.ID,
				OrderID:            orders[i].ID,
				CommissionType:     constants.AffiliateCommissionTypeOrder,
				BaseAmount:         money.FromDecimal(decimal.RequireFromString("80.00")),
				RatePercent:        money.FromDecimal(decimal.RequireFromString("10.00")),
				CommissionAmount:   money.FromDecimal(decimal.RequireFromString("8.00")),
				Status:             constants.AffiliateCommissionStatusAvailable,
			}
		}
		if err := db.CreateInBatches(&commissions, 500).Error; err != nil {
			t.Fatalf("seed 5000 commissions: %v", err)
		}
		if err := db.Where("key = ?", "migration/affiliate_commission_snapshot_backfill_v1").Delete(&settingsstore.SettingRecord{}).Error; err != nil {
			t.Fatalf("reset marker: %v", err)
		}

		runtime.GC()
		var m1, m2 runtime.MemStats
		runtime.ReadMemStats(&m1)
		start := time.Now()
		err := migrations.EnsureAffiliateCommissionSnapshotBackfillMigration()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&m2)
		if err != nil {
			t.Fatalf("run %d backfill failed: %v", run, err)
		}
		var heapDelta uint64
		if m2.TotalAlloc > m1.TotalAlloc {
			heapDelta = m2.TotalAlloc - m1.TotalAlloc
		}
		if heapDelta > maxHeapDeltaBytes {
			maxHeapDeltaBytes = heapDelta
		}

		var populated int64
		if err := db.Model(&affiliatedomain.Commission{}).Where("commission_snapshot IS NOT NULL").Count(&populated).Error; err != nil {
			t.Fatalf("count populated: %v", err)
		}
		if populated != rowCount {
			t.Fatalf("expected %d populated snapshots, got %d", rowCount, populated)
		}
		durations = append(durations, elapsed)
		cleanup()
	}

	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	median := durations[len(durations)/2]
	maxAllocMB := float64(maxHeapDeltaBytes) / (1024 * 1024)
	t.Logf("Backfill 5000 rows on PG (5 runs): median=%v min=%v max=%v maxTotalAlloc=%.2f MB", median, durations[0], durations[4], maxAllocMB)
	if median > 2*time.Second {
		t.Fatalf("backfill median %v exceeded 2s threshold", median)
	}
	if maxAllocMB > 100 {
		t.Fatalf("backfill alloc %.2f MB exceeded 100 MB threshold", maxAllocMB)
	}
}

func TestPR02TenChildrenPerf(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("set RUN_AFFILIATE_PERF=1 to run PR-02 perf test")
	}
	db, _ := openPostgresTestSchema(t, "pr02_perf")
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	promoter := createAffiliateTestUser(t, db, "pr02-perf-promoter@example.com")
	buyer := createAffiliateTestUser(t, db, "pr02-perf-buyer@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "PR02PRF1", constants.AffiliateProfileStatusActive)

	cat := categorydomain.Category{
		Slug:     "pr02-perf-cat",
		NameJSON: jsonmap.JSON{"zh-CN": "测试分类"},
	}
	if err := db.Create(&cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}
	zeroRate := money.FromDecimal(decimal.Zero)
	tenRate := money.FromDecimal(decimal.NewFromInt(10))
	products := make([]productdomain.Product, 10)
	for i := 0; i < 10; i++ {
		rate := &tenRate
		if i%2 == 0 {
			rate = &zeroRate
		}
		products[i] = productdomain.Product{
			CategoryID:           cat.ID,
			Slug:                 fmt.Sprintf("pr02-perf-prod-%d", i),
			TitleJSON:            jsonmap.JSON{"zh-CN": fmt.Sprintf("商品%d", i)},
			PriceAmount:          money.FromDecimal(decimal.NewFromInt(10)),
			IsActive:             true,
			AffiliateRatePercent: rate,
		}
	}
	if err := db.Create(&products).Error; err != nil {
		t.Fatalf("seed products: %v", err)
	}

	const iterations = 1000
	now := time.Now()
	parents := make([]orderdomain.Order, iterations)
	for i := 0; i < iterations; i++ {
		parents[i] = orderdomain.Order{
			OrderNo:            fmt.Sprintf("PR02-P-%04d", i),
			UserID:             buyer.ID,
			Status:             constants.OrderStatusPaid,
			Currency:           "CNY",
			TotalAmount:        money.FromDecimal(decimal.NewFromInt(100)),
			AffiliateProfileID: &profile.ID,
			AffiliateCode:      profile.AffiliateCode,
			PaidAt:             &now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
	}
	if err := db.CreateInBatches(&parents, 200).Error; err != nil {
		t.Fatalf("seed parents: %v", err)
	}
	children := make([]orderdomain.Order, 0, iterations*10)
	for i := 0; i < iterations; i++ {
		pid := parents[i].ID
		for c := 0; c < 10; c++ {
			children = append(children, orderdomain.Order{
				OrderNo:     fmt.Sprintf("PR02-C-%04d-%02d", i, c),
				ParentID:    &pid,
				UserID:      buyer.ID,
				Status:      constants.OrderStatusPaid,
				Currency:    "CNY",
				TotalAmount: money.FromDecimal(decimal.NewFromInt(10)),
				PaidAt:      &now,
				CreatedAt:   now,
				UpdatedAt:   now,
			})
		}
	}
	if err := db.CreateInBatches(&children, 500).Error; err != nil {
		t.Fatalf("seed children: %v", err)
	}
	items := make([]orderdomain.OrderItem, 0, iterations*10)
	for idx := range children {
		c := idx % 10
		items = append(items, orderdomain.OrderItem{
			OrderID:    children[idx].ID,
			ProductID:  products[c].ID,
			TitleJSON:  jsonmap.JSON{"zh-CN": fmt.Sprintf("商品%d", c)},
			Quantity:   1,
			UnitPrice:  money.FromDecimal(decimal.NewFromInt(10)),
			TotalPrice: money.FromDecimal(decimal.NewFromInt(10)),
		})
	}
	if err := db.CreateInBatches(&items, 500).Error; err != nil {
		t.Fatalf("seed items: %v", err)
	}

	settingSvc := settingsapp.NewService(memorysettings.New())
	_, _ = settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 10})
	affStore := affiliategormstore.New(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	prodStore := productgormstore.NewProductStore(db)
	skuStore := productgormstore.NewSKUStore(db)
	svc := affiliateapp.NewService(affStore, userstore.New(db), orderStore, prodStore, skuStore, settingSvc)
	svc.SetOrderTxRunner(testOrderTxRunner{orders: orderStore})

	var sqlCount atomic.Int64
	_ = db.Callback().Query().After("gorm:query").Register("pr02_count_query", func(*gorm.DB) { sqlCount.Add(1) })
	_ = db.Callback().Update().After("gorm:update").Register("pr02_count_update", func(*gorm.DB) { sqlCount.Add(1) })
	_ = db.Callback().Create().After("gorm:create").Register("pr02_count_create", func(*gorm.DB) { sqlCount.Add(1) })

	paidLat := make([]time.Duration, 0, iterations)
	for i := 0; i < iterations; i++ {
		start := time.Now()
		if err := svc.HandleOrderPaid(parents[i].ID); err != nil {
			t.Fatalf("HandleOrderPaid %d: %v", i, err)
		}
		paidLat = append(paidLat, time.Since(start))
	}

	refundLat := make([]time.Duration, 0, iterations)
	var maxReconcileSQL int64
	for i := 0; i < iterations; i++ {
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", parents[i].ID).Updates(map[string]any{
			"refunded_amount": money.FromDecimal(decimal.NewFromInt(50)),
			"status":          constants.OrderStatusPartiallyRefunded,
		}).Error; err != nil {
			t.Fatalf("update parent refunded %d: %v", i, err)
		}
		ord, err := orderStore.GetByID(parents[i].ID)
		if err != nil {
			t.Fatalf("GetByID %d: %v", i, err)
		}
		before := sqlCount.Load()
		start := time.Now()
		if err := svc.ReconcileOrderCommission(affStore, ord, "perf"); err != nil {
			t.Fatalf("ReconcileOrderCommission %d: %v", i, err)
		}
		refundLat = append(refundLat, time.Since(start))
		if delta := sqlCount.Load() - before; delta > maxReconcileSQL {
			maxReconcileSQL = delta
		}
	}

	sort.Slice(paidLat, func(i, j int) bool { return paidLat[i] < paidLat[j] })
	sort.Slice(refundLat, func(i, j int) bool { return refundLat[i] < refundLat[j] })
	t.Logf("PR02 (10 children, %d iters): HandleOrderPaid p50=%v p95=%v; Reconcile p50=%v p95=%v maxReconcileSQL=%d",
		iterations, paidLat[iterations/2], paidLat[iterations*95/100], refundLat[iterations/2], refundLat[iterations*95/100], maxReconcileSQL)
	if maxReconcileSQL > 5 {
		t.Fatalf("ReconcileOrderCommission executed %d SQL statements (> 5)", maxReconcileSQL)
	}
}

type testOrderCommissionTx struct{ tx ordercontract.Transaction }

func (a testOrderCommissionTx) GetOrderForUpdate(id uint) (*orderdomain.Order, error) {
	return a.tx.Orders().GetByIDForUpdate(id)
}
func (a testOrderCommissionTx) GetOrdersByIDs(ids []uint) ([]orderdomain.Order, error) {
	return a.tx.Orders().GetByIDs(ids)
}
func (a testOrderCommissionTx) Affiliates() affiliatecontract.Store { return a.tx.Affiliates() }

type testOrderTxRunner struct{ orders ordercontract.Store }

func (r testOrderTxRunner) WithinOrderTransaction(fn func(tx affiliatecontract.OrderCommissionTx) error) error {
	return r.orders.WithinTransaction(func(tx ordercontract.Transaction) error {
		return fn(testOrderCommissionTx{tx: tx})
	})
}

func TestPR02FrozenCommissionConsecutiveRefundsWarningAndReject(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	user := createAffiliateTestUser(t, db, "pr02-frozen@example.com")
	profile := createAffiliateTestProfile(t, db, user.ID, "PR02FRZ1", constants.AffiliateProfileStatusActive)
	order := orderdomain.Order{
		OrderNo:     "ORD-PR02-FRZ-1",
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	comm := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			InitialCommission: money.FromDecimal(decimal.NewFromInt(10)),
			UncappedTotal:     money.FromDecimal(decimal.NewFromInt(10)),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.NewFromInt(100)),
					BaseAmount:  money.FromDecimal(decimal.NewFromInt(100)),
					RatePercent: money.FromDecimal(decimal.NewFromInt(10)),
					Commission:  money.FromDecimal(decimal.NewFromInt(10)),
				},
			},
		},
		Status: constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&comm).Error; err != nil {
		t.Fatalf("create comm: %v", err)
	}

	req, err := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{
		Amount:  decimal.NewFromInt(10),
		Channel: "usdt",
		Account: "TRC20-FRZ",
	})
	if err != nil {
		t.Fatalf("ApplyWithdraw: %v", err)
	}

	order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(50))
	order.Status = constants.OrderStatusPartiallyRefunded
	if err := svc.ReconcileOrderCommission(store, &order, "refund_1"); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(75))
	if err := svc.ReconcileOrderCommission(store, &order, "refund_2"); err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	if err := svc.ReconcileOrderCommission(store, &order, "refund_2_retry"); err != nil {
		t.Fatalf("reconcile 2 retry: %v", err)
	}

	var frozen affiliatedomain.Commission
	if err := db.First(&frozen, comm.ID).Error; err != nil {
		t.Fatalf("reload frozen: %v", err)
	}
	if frozen.CommissionAmount.String() != "10.00" || frozen.DeferredRefundDeduct.String() != "7.50" {
		t.Fatalf("expected amount=10.00 deferred=7.50, got amount=%s deferred=%s", frozen.CommissionAmount.String(), frozen.DeferredRefundDeduct.String())
	}

	withdraws, total, err := svc.ListAdminWithdraws(affiliateapp.AdminWithdrawListFilter{Page: 1, PageSize: 10})
	if err != nil || total != 1 || len(withdraws) != 1 {
		t.Fatalf("ListAdminWithdraws: total=%d len=%d err=%v", total, len(withdraws), err)
	}
	if !withdraws[0].HasRefundWarning || withdraws[0].RefundDeductWarningAmount.String() != "7.50" {
		t.Fatalf("expected refund warning 7.50, got has=%v amount=%s", withdraws[0].HasRefundWarning, withdraws[0].RefundDeductWarningAmount.String())
	}

	if _, err := svc.ReviewWithdraw(1, req.ID, constants.AffiliateWithdrawActionReject, "refund happened"); err != nil {
		t.Fatalf("reject withdraw: %v", err)
	}
	var afterReject affiliatedomain.Commission
	if err := db.First(&afterReject, comm.ID).Error; err != nil {
		t.Fatalf("reload after reject: %v", err)
	}
	if afterReject.CommissionAmount.String() != "2.50" || afterReject.BaseAmount.String() != "25.00" ||
		afterReject.DeferredRefundDeduct.String() != "0.00" || afterReject.WithdrawRequestID != nil ||
		afterReject.Status != constants.AffiliateCommissionStatusAvailable {
		t.Fatalf("unexpected row after reject: %+v", afterReject)
	}
}

func TestPR02RejectedOriginalRowStillSuppliesSnapshotForFrozenSplitRow(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	user := createAffiliateTestUser(t, db, "pr02-rej-snap@example.com")
	profile := createAffiliateTestProfile(t, db, user.ID, "PR02REJS", constants.AffiliateProfileStatusActive)
	order := orderdomain.Order{
		OrderNo:     "ORD-PR02-REJS-1",
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	req := affiliatedomain.WithdrawRequest{
		AffiliateProfileID: profile.ID,
		Amount:             money.FromDecimal(decimal.NewFromInt(10)),
		Channel:            "usdt",
		Account:            "A1",
		Status:             constants.AffiliateWithdrawStatusPendingReview,
	}
	if err := db.Create(&req).Error; err != nil {
		t.Fatalf("create withdraw: %v", err)
	}
	origFree := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(50)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(20)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			InitialCommission: money.FromDecimal(decimal.NewFromInt(20)),
			UncappedTotal:     money.FromDecimal(decimal.NewFromInt(20)),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.NewFromInt(100)),
					BaseAmount:  money.FromDecimal(decimal.NewFromInt(100)),
					RatePercent: money.FromDecimal(decimal.NewFromInt(20)),
					Commission:  money.FromDecimal(decimal.NewFromInt(20)),
				},
			},
		},
		Status: constants.AffiliateCommissionStatusAvailable,
	}
	splitFrozen := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     "sp001122334455",
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(50)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(20)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		WithdrawRequestID:  &req.ID,
		Status:             constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&origFree).Error; err != nil {
		t.Fatalf("seed orig: %v", err)
	}
	if err := db.Create(&splitFrozen).Error; err != nil {
		t.Fatalf("seed split: %v", err)
	}

	order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(50))
	order.Status = constants.OrderStatusPartiallyRefunded
	if err := svc.ReconcileOrderCommission(store, &order, "refund_half"); err != nil {
		t.Fatalf("reconcile half: %v", err)
	}
	var gotOrig affiliatedomain.Commission
	_ = db.First(&gotOrig, origFree.ID).Error
	if gotOrig.Status != constants.AffiliateCommissionStatusRejected || gotOrig.CommissionAmount.String() != "0.00" {
		t.Fatalf("orig row should be rejected & 0, got status=%s amount=%s", gotOrig.Status, gotOrig.CommissionAmount.String())
	}

	order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(80))
	if err := svc.ReconcileOrderCommission(store, &order, "refund_more"); err != nil {
		t.Fatalf("reconcile more: %v", err)
	}
	var gotSplit affiliatedomain.Commission
	_ = db.First(&gotSplit, splitFrozen.ID).Error
	if gotSplit.DeferredRefundDeduct.String() != "6.00" {
		t.Fatalf("expected frozen split row deferred=6.00 read from rejected orig snapshot, got %s", gotSplit.DeferredRefundDeduct.String())
	}

	if _, err := svc.ReviewWithdraw(1, req.ID, constants.AffiliateWithdrawActionPay, ""); err != nil {
		t.Fatalf("pay withdraw: %v", err)
	}
	_ = db.First(&gotSplit, splitFrozen.ID).Error
	if gotSplit.Status != constants.AffiliateCommissionStatusWithdrawn || gotSplit.DeferredRefundDeduct.String() != "0.00" {
		t.Fatalf("pay must mark withdrawn and clear deferred_refund_deduct, got status=%s deferred=%s", gotSplit.Status, gotSplit.DeferredRefundDeduct.String())
	}
}

func TestPR02HistoricalBaselineRefundDoesNotDoubleDeduct(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	user := createAffiliateTestUser(t, db, "pr02-base@example.com")
	profile := createAffiliateTestProfile(t, db, user.ID, "PR02BASE", constants.AffiliateProfileStatusActive)
	order := orderdomain.Order{
		OrderNo:        "ORD-PR02-BASE-1",
		Status:         constants.OrderStatusPartiallyRefunded,
		Currency:       "CNY",
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(200)),
		RefundedAmount: money.FromDecimal(decimal.NewFromInt(125)),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	comm := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(150)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(15)),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			BaselineRootRefunded: money.FromDecimal(decimal.NewFromInt(50)),
			InitialCommission:    money.FromDecimal(decimal.NewFromInt(15)),
			UncappedTotal:        money.FromDecimal(decimal.NewFromInt(15)),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.NewFromInt(150)),
					BaseAmount:  money.FromDecimal(decimal.NewFromInt(150)),
					RatePercent: money.FromDecimal(decimal.NewFromInt(10)),
					Commission:  money.FromDecimal(decimal.NewFromInt(15)),
				},
			},
		},
		Status: constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&comm).Error; err != nil {
		t.Fatalf("seed comm: %v", err)
	}

	if err := svc.ReconcileOrderCommission(store, &order, "post_migration_refund"); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	var got affiliatedomain.Commission
	if err := db.First(&got, comm.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.CommissionAmount.String() != "7.50" {
		t.Fatalf("expected 7.50 (50%% of 15.00 baseline), got %s", got.CommissionAmount.String())
	}
}

func TestPR02PostgresConcurrentHandleOrderPaidAndRefund(t *testing.T) {
	db, _ := openPostgresTestSchema(t, "pr02_conc")
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	promoter := createAffiliateTestUser(t, db, "conc-promo@example.com")
	buyer := createAffiliateTestUser(t, db, "conc-buyer@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "CONCPR02", constants.AffiliateProfileStatusActive)
	cat := categorydomain.Category{Slug: "conc-cat", NameJSON: jsonmap.JSON{"zh-CN": "并发分类"}}
	if err := db.Create(&cat).Error; err != nil {
		t.Fatalf("seed cat: %v", err)
	}
	ten := money.FromDecimal(decimal.NewFromInt(10))
	prod := productdomain.Product{
		CategoryID: cat.ID, Slug: "conc-prod", TitleJSON: jsonmap.JSON{"zh-CN": "并发商品"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(100)), IsActive: true, AffiliateRatePercent: &ten,
	}
	if err := db.Create(&prod).Error; err != nil {
		t.Fatalf("seed prod: %v", err)
	}

	settingSvc := settingsapp.NewService(memorysettings.New())
	_, _ = settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 10})
	affStore := affiliategormstore.New(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := affiliateapp.NewService(affStore, userstore.New(db), orderStore, productgormstore.NewProductStore(db), productgormstore.NewSKUStore(db), settingSvc)
	svc.SetOrderTxRunner(testOrderTxRunner{orders: orderStore})

	now := time.Now()
	const rounds = 10
	for r := 0; r < rounds; r++ {
		order := orderdomain.Order{
			OrderNo: fmt.Sprintf("CONC-ORD-%d", r), UserID: buyer.ID, Status: constants.OrderStatusPaid,
			Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
			AffiliateProfileID: &profile.ID, AffiliateCode: profile.AffiliateCode, PaidAt: &now,
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("create order %d: %v", r, err)
		}
		item := orderdomain.OrderItem{
			OrderID: order.ID, ProductID: prod.ID, TitleJSON: prod.TitleJSON,
			Quantity: 1, UnitPrice: money.FromDecimal(decimal.NewFromInt(100)), TotalPrice: money.FromDecimal(decimal.NewFromInt(100)),
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("create item %d: %v", r, err)
		}

		start := make(chan struct{})
		errCh := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			errCh <- svc.HandleOrderPaid(order.ID)
		}()
		go func() {
			defer wg.Done()
			<-start
			errCh <- orderStore.WithinTransaction(func(tx ordercontract.Transaction) error {
				locked, err := tx.Orders().GetByIDForUpdate(order.ID)
				if err != nil || locked == nil {
					return err
				}
				if err := tx.Orders().UpdateFields(order.ID, map[string]any{
					"refunded_amount": money.FromDecimal(decimal.NewFromInt(40)),
					"status":          constants.OrderStatusPartiallyRefunded,
				}); err != nil {
					return err
				}
				updated, err := tx.Orders().GetByID(order.ID)
				if err != nil {
					return err
				}
				return svc.ReconcileOrderCommission(tx.Affiliates(), updated, "concurrent_refund")
			})
		}()
		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			if err != nil {
				t.Fatalf("round %d concurrent error: %v", r, err)
			}
		}

		got, err := affStore.GetCommissionByOrderAndProfile(order.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
		if err != nil || got == nil {
			t.Fatalf("round %d missing commission: got=%+v err=%v", r, got, err)
		}
		if got.CommissionAmount.String() != "6.00" {
			t.Fatalf("round %d race detected: CommissionAmount=%s, want 6.00", r, got.CommissionAmount.String())
		}
	}
}

func TestPR03GetProfileStatsBatchPerf(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("set RUN_AFFILIATE_PERF=1 to run PR-03 GetProfileStatsBatch perf test")
	}
	db, _ := openPostgresTestSchema(t, "pr03_stats_perf")
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	const profileCount = 100
	const commPerProfile = 100
	users := make([]userdomain.User, profileCount)
	for i := 0; i < profileCount; i++ {
		users[i] = userdomain.User{
			Email:        fmt.Sprintf("pr03-stats-%03d@example.com", i),
			PasswordHash: "h",
			Status:       constants.UserStatusActive,
		}
	}
	if err := db.CreateInBatches(&users, 100).Error; err != nil {
		t.Fatalf("seed users: %v", err)
	}
	profiles := make([]affiliatedomain.Profile, profileCount)
	profileIDs := make([]uint, profileCount)
	for i := 0; i < profileCount; i++ {
		profiles[i] = affiliatedomain.Profile{
			UserID:        users[i].ID,
			AffiliateCode: fmt.Sprintf("PR03S%03d", i),
			Status:        constants.AffiliateProfileStatusActive,
		}
	}
	if err := db.CreateInBatches(&profiles, 100).Error; err != nil {
		t.Fatalf("seed profiles: %v", err)
	}
	for i := range profiles {
		profileIDs[i] = profiles[i].ID
	}

	orders := make([]orderdomain.Order, profileCount*commPerProfile)
	for i := range orders {
		orders[i] = orderdomain.Order{
			OrderNo:     fmt.Sprintf("PR03-ORD-%05d", i),
			Status:      constants.OrderStatusPaid,
			Currency:    "CNY",
			TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
		}
	}
	if err := db.CreateInBatches(&orders, 500).Error; err != nil {
		t.Fatalf("seed orders: %v", err)
	}
	withdraws := make([]affiliatedomain.WithdrawRequest, profileCount)
	for i := range withdraws {
		withdraws[i] = affiliatedomain.WithdrawRequest{
			AffiliateProfileID: profiles[i].ID,
			Amount:             money.FromDecimal(decimal.NewFromInt(100)),
			Channel:            "usdt",
			Account:            "A",
			Status:             constants.AffiliateWithdrawStatusPendingReview,
		}
	}
	if err := db.CreateInBatches(&withdraws, 100).Error; err != nil {
		t.Fatalf("seed withdraws: %v", err)
	}

	commissions := make([]affiliatedomain.Commission, 0, profileCount*commPerProfile)
	for p := 0; p < profileCount; p++ {
		for j := 0; j < commPerProfile; j++ {
			ordIdx := p*commPerProfile + j
			c := affiliatedomain.Commission{
				AffiliateProfileID: profiles[p].ID,
				OrderID:            orders[ordIdx].ID,
				CommissionType:     constants.AffiliateCommissionTypeOrder,
				BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
				RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
				CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
			}
			switch j % 5 {
			case 0:
				c.Status = constants.AffiliateCommissionStatusPendingConfirm
			case 1:
				c.Status = constants.AffiliateCommissionStatusAvailable
			case 2:
				c.Status = constants.AffiliateCommissionStatusAvailable
				wid := withdraws[p].ID
				c.WithdrawRequestID = &wid
			case 3:
				c.Status = constants.AffiliateCommissionStatusWithdrawn
			default:
				c.Status = constants.AffiliateCommissionStatusRejected
			}
			commissions = append(commissions, c)
		}
	}
	if err := db.CreateInBatches(&commissions, 500).Error; err != nil {
		t.Fatalf("seed commissions: %v", err)
	}

	store := affiliategormstore.New(db)
	if _, err := store.GetProfileStatsBatch(profileIDs); err != nil {
		t.Fatalf("warmup: %v", err)
	}
	durations := make([]time.Duration, 0, 7)
	for r := 0; r < 7; r++ {
		start := time.Now()
		res, err := store.GetProfileStatsBatch(profileIDs)
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("run %d: %v", r, err)
		}
		if len(res) != profileCount {
			t.Fatalf("expected %d stats, got %d", profileCount, len(res))
		}
		durations = append(durations, elapsed)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	t.Logf("GetProfileStatsBatch (100 profiles, 10000 commissions, 7 runs): median=%v min=%v max=%v",
		durations[len(durations)/2], durations[0], durations[len(durations)-1])
	if durations[len(durations)/2] > 50*time.Millisecond {
		t.Fatalf("GetProfileStatsBatch median %v exceeded 50ms threshold", durations[len(durations)/2])
	}
}

func TestPR03GuestSameEmailSelfReferralBlockedAndDashboardFourBuckets(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "Partner.Self@Example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "SELFG001", constants.AffiliateProfileStatusActive)
	createAffiliateTestClick(t, db, profile.ID, "vk-self-guest", time.Now().Add(-5*time.Minute))

	if pid, code, err := svc.ResolveOrderAffiliateSnapshot(0, profile.AffiliateCode, "vk-self-guest", "partner.self@example.com"); err != nil || pid != nil || code != "" {
		t.Fatalf("same-email guest click must be blocked, got pid=%v code=%q err=%v", pid, code, err)
	}
	if pid, code, err := svc.ResolveOrderAffiliateSnapshot(0, profile.AffiliateCode, "", "PARTNER.SELF@example.com"); err != nil || pid != nil || code != "" {
		t.Fatalf("same-email guest code must be blocked, got pid=%v code=%q err=%v", pid, code, err)
	}
	if pid, code, err := svc.ResolveOrderAffiliateSnapshot(0, profile.AffiliateCode, "", "other-guest@example.com"); err != nil || pid == nil || *pid != profile.ID || code != profile.AffiliateCode {
		t.Fatalf("other-email guest must succeed, got pid=%v code=%q err=%v", pid, code, err)
	}

	req := affiliatedomain.WithdrawRequest{
		AffiliateProfileID: profile.ID,
		Amount:             money.FromDecimal(decimal.NewFromInt(12)),
		Channel:            "usdt",
		Account:            "A",
		Status:             constants.AffiliateWithdrawStatusPendingReview,
	}
	if err := db.Create(&req).Error; err != nil {
		t.Fatalf("create withdraw: %v", err)
	}
	for _, c := range []affiliatedomain.Commission{
		{AffiliateProfileID: profile.ID, OrderID: 1, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(5)), Status: constants.AffiliateCommissionStatusPendingConfirm},
		{AffiliateProfileID: profile.ID, OrderID: 2, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(8)), Status: constants.AffiliateCommissionStatusAvailable},
		{AffiliateProfileID: profile.ID, OrderID: 3, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(12)), Status: constants.AffiliateCommissionStatusAvailable, WithdrawRequestID: &req.ID},
		{AffiliateProfileID: profile.ID, OrderID: 4, CommissionType: "order", CommissionAmount: money.FromDecimal(decimal.NewFromInt(20)), Status: constants.AffiliateCommissionStatusWithdrawn},
	} {
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed comm: %v", err)
		}
	}
	dash, err := svc.GetUserDashboard(promoter.ID)
	if err != nil {
		t.Fatalf("GetUserDashboard: %v", err)
	}
	if dash.PendingCommission.String() != "5.00" ||
		dash.AvailableCommission.String() != "8.00" ||
		dash.WithdrawingCommission.String() != "12.00" ||
		dash.WithdrawnCommission.String() != "20.00" {
		t.Fatalf("four-bucket dashboard mismatch: %+v", dash)
	}
}

func TestGate1PostgresConcurrentApplyWithdrawAndRefundNoDeadlock(t *testing.T) {
	db, _ := openPostgresTestSchema(t, "gate1_wd_ref")
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "g1-wd-ref@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "G1WDREF1", constants.AffiliateProfileStatusActive)
	settingSvc := settingsapp.NewService(memorysettings.New())
	_, _ = settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled:           true,
		CommissionRate:    10,
		MinWithdrawAmount: 1,
		WithdrawChannels:  []string{"usdt"},
	})
	affStore := affiliategormstore.New(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := affiliateapp.NewService(affStore, userstore.New(db), orderStore, nil, nil, settingSvc)

	now := time.Now()
	for round := 0; round < 10; round++ {
		order := orderdomain.Order{
			OrderNo:            fmt.Sprintf("G1-WD-REF-%d", round),
			UserID:             promoter.ID + 100,
			Status:             constants.OrderStatusPaid,
			Currency:           "CNY",
			TotalAmount:        money.FromDecimal(decimal.NewFromInt(100)),
			AffiliateProfileID: &profile.ID,
			PaidAt:             &now,
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("seed order %d: %v", round, err)
		}
		comm := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     constants.AffiliateCommissionTypeOrder,
			BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
			RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
			CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
			CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
				InitialCommission: money.FromDecimal(decimal.NewFromInt(10)),
				UncappedTotal:     money.FromDecimal(decimal.NewFromInt(10)),
				Items: []affiliatedomain.CommissionSnapshotItem{
					{
						OrderID:     order.ID,
						OrderTotal:  money.FromDecimal(decimal.NewFromInt(100)),
						BaseAmount:  money.FromDecimal(decimal.NewFromInt(100)),
						RatePercent: money.FromDecimal(decimal.NewFromInt(10)),
						Commission:  money.FromDecimal(decimal.NewFromInt(10)),
					},
				},
			},
			Status: constants.AffiliateCommissionStatusAvailable,
		}
		if err := db.Create(&comm).Error; err != nil {
			t.Fatalf("seed comm %d: %v", round, err)
		}

		start := make(chan struct{})
		var wdErr, refErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, wdErr = svc.ApplyWithdraw(promoter.ID, affiliateapp.WithdrawApplyInput{
				Amount:  decimal.NewFromInt(4),
				Channel: "usdt",
				Account: "TRC20",
			})
		}()
		go func() {
			defer wg.Done()
			<-start
			refErr = orderStore.WithinTransaction(func(tx ordercontract.Transaction) error {
				locked, err := tx.Orders().GetByIDForUpdate(order.ID)
				if err != nil || locked == nil {
					return err
				}
				if err := tx.Orders().UpdateFields(order.ID, map[string]any{
					"refunded_amount": money.FromDecimal(decimal.NewFromInt(50)),
					"status":          constants.OrderStatusPartiallyRefunded,
				}); err != nil {
					return err
				}
				updated, err := tx.Orders().GetByID(order.ID)
				if err != nil {
					return err
				}
				return svc.ReconcileOrderCommission(tx.Affiliates(), updated, "concurrent_refund")
			})
		}()
		close(start)
		wg.Wait()
		if wdErr != nil || refErr != nil {
			t.Fatalf("round %d concurrent ApplyWithdraw vs Refund failed: wdErr=%v refErr=%v", round, wdErr, refErr)
		}

		var rows []affiliatedomain.Commission
		if err := db.Where("order_id = ? AND status <> ?", order.ID, constants.AffiliateCommissionStatusRejected).Find(&rows).Error; err != nil {
			t.Fatalf("reload rows %d: %v", round, err)
		}
		net := decimal.Zero
		for _, r := range rows {
			net = net.Add(r.CommissionAmount.Decimal.Sub(r.DeferredRefundDeduct.Decimal))
		}
		if net.StringFixed(2) != "5.00" {
			t.Fatalf("round %d net commission=%s, want 5.00 (rows=%+v)", round, net.StringFixed(2), rows)
		}
		_ = db.Where("order_id = ?", order.ID).Delete(&affiliatedomain.Commission{}).Error
	}
}

func TestGate1PostgresConcurrentSplitApplyWithdraw(t *testing.T) {
	db, _ := openPostgresTestSchema(t, "gate1_conc_wd")
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "g1-conc-wd@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "G1CONCWD", constants.AffiliateProfileStatusActive)
	settingSvc := settingsapp.NewService(memorysettings.New())
	_, _ = settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled:           true,
		CommissionRate:    10,
		MinWithdrawAmount: 1,
		WithdrawChannels:  []string{"usdt"},
	})
	svc := affiliateapp.NewService(affiliategormstore.New(db), userstore.New(db), nil, nil, nil, settingSvc)

	for round := 0; round < 10; round++ {
		order := orderdomain.Order{
			OrderNo:     fmt.Sprintf("G1-CWD-%d", round),
			Status:      constants.OrderStatusPaid,
			Currency:    "CNY",
			TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("seed order: %v", err)
		}
		comm := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID,
			OrderID:            order.ID,
			CommissionType:     constants.AffiliateCommissionTypeOrder,
			BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
			RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
			CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
			Status:             constants.AffiliateCommissionStatusAvailable,
		}
		if err := db.Create(&comm).Error; err != nil {
			t.Fatalf("seed comm: %v", err)
		}

		start := make(chan struct{})
		var err1, err2 error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, err1 = svc.ApplyWithdraw(promoter.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(4), Channel: "usdt", Account: "A1"})
		}()
		go func() {
			defer wg.Done()
			<-start
			_, err2 = svc.ApplyWithdraw(promoter.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(6), Channel: "usdt", Account: "A2"})
		}()
		close(start)
		wg.Wait()
		if err1 != nil || err2 != nil {
			t.Fatalf("round %d concurrent split ApplyWithdraw failed: err1=%v err2=%v", round, err1, err2)
		}
	}
}

func TestGate1ReviewWithdrawPayShiftsUnabsorbedRefundDeductToSiblings(t *testing.T) {
	t.Run("sibling_pending_withdraw", func(t *testing.T) {
		svc, db, store := setupAffiliateServiceTest(t)
		if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		user := createAffiliateTestUser(t, db, "g1-shift-wd@example.com")
		profile := createAffiliateTestProfile(t, db, user.ID, "G1SHFT1", constants.AffiliateProfileStatusActive)
		order := orderdomain.Order{OrderNo: "G1-SHFT-1", Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(100)), AffiliateProfileID: &profile.ID}
		_ = db.Create(&order).Error
		comm := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID, OrderID: order.ID, CommissionType: constants.AffiliateCommissionTypeOrder,
			BaseAmount: money.FromDecimal(decimal.NewFromInt(100)), RatePercent: money.FromDecimal(decimal.NewFromInt(10)), CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)),
			CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
				InitialCommission: money.FromDecimal(decimal.NewFromInt(10)), UncappedTotal: money.FromDecimal(decimal.NewFromInt(10)),
				Items: []affiliatedomain.CommissionSnapshotItem{{OrderID: order.ID, OrderTotal: money.FromDecimal(decimal.NewFromInt(100)), BaseAmount: money.FromDecimal(decimal.NewFromInt(100)), RatePercent: money.FromDecimal(decimal.NewFromInt(10)), Commission: money.FromDecimal(decimal.NewFromInt(10))}},
			},
			Status: constants.AffiliateCommissionStatusAvailable,
		}
		_ = db.Create(&comm).Error

		w1, err := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(4), Channel: "usdt", Account: "W1"})
		if err != nil {
			t.Fatalf("w1: %v", err)
		}
		w2, err := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(6), Channel: "usdt", Account: "W2"})
		if err != nil {
			t.Fatalf("w2: %v", err)
		}

		order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(50))
		order.Status = constants.OrderStatusPartiallyRefunded
		if err := svc.ReconcileOrderCommission(store, &order, "half_refund"); err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if _, err := svc.ReviewWithdraw(1, w2.ID, constants.AffiliateWithdrawActionPay, ""); err != nil {
			t.Fatalf("pay w2: %v", err)
		}

		list, _, err := svc.ListAdminWithdraws(affiliateapp.AdminWithdrawListFilter{Page: 1, PageSize: 10})
		if err != nil {
			t.Fatalf("list withdraws: %v", err)
		}
		var w1Item *affiliatedomain.WithdrawRequest
		for i := range list {
			if list[i].ID == w1.ID {
				w1Item = &list[i]
			}
		}
		if w1Item == nil || !w1Item.HasRefundWarning || w1Item.RefundDeductWarningAmount.String() != "4.00" {
			t.Fatalf("expected W1 to carry shifted warning 4.00, got %+v", w1Item)
		}
		if _, err := svc.ReviewWithdraw(1, w1.ID, constants.AffiliateWithdrawActionReject, "already overpaid"); err != nil {
			t.Fatalf("reject w1: %v", err)
		}
		dash, _ := svc.GetUserDashboard(user.ID)
		if dash.AvailableCommission.String() != "0.00" || dash.WithdrawnCommission.String() != "6.00" {
			t.Fatalf("unexpected dashboard after rejecting W1: %+v", dash)
		}
	})

	t.Run("sibling_free_row", func(t *testing.T) {
		svc, db, store := setupAffiliateServiceTest(t)
		if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}, &affiliatedomain.WithdrawRequest{}); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		user := createAffiliateTestUser(t, db, "g1-shift-free@example.com")
		profile := createAffiliateTestProfile(t, db, user.ID, "G1SHFT2", constants.AffiliateProfileStatusActive)
		order := orderdomain.Order{OrderNo: "G1-SHFT-2", Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(100)), AffiliateProfileID: &profile.ID}
		_ = db.Create(&order).Error
		comm := affiliatedomain.Commission{
			AffiliateProfileID: profile.ID, OrderID: order.ID, CommissionType: constants.AffiliateCommissionTypeOrder,
			BaseAmount: money.FromDecimal(decimal.NewFromInt(100)), RatePercent: money.FromDecimal(decimal.NewFromInt(10)), CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)),
			CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
				InitialCommission: money.FromDecimal(decimal.NewFromInt(10)), UncappedTotal: money.FromDecimal(decimal.NewFromInt(10)),
				Items: []affiliatedomain.CommissionSnapshotItem{{OrderID: order.ID, OrderTotal: money.FromDecimal(decimal.NewFromInt(100)), BaseAmount: money.FromDecimal(decimal.NewFromInt(100)), RatePercent: money.FromDecimal(decimal.NewFromInt(10)), Commission: money.FromDecimal(decimal.NewFromInt(10))}},
			},
			Status: constants.AffiliateCommissionStatusAvailable,
		}
		_ = db.Create(&comm).Error

		w1, _ := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(6), Channel: "usdt", Account: "W1"})
		w2, _ := svc.ApplyWithdraw(user.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(4), Channel: "usdt", Account: "W2"})
		order.RefundedAmount = money.FromDecimal(decimal.NewFromInt(50))
		order.Status = constants.OrderStatusPartiallyRefunded
		_ = svc.ReconcileOrderCommission(store, &order, "half_refund")
		_, _ = svc.ReviewWithdraw(1, w1.ID, constants.AffiliateWithdrawActionReject, "reject w1 first")
		if _, err := svc.ReviewWithdraw(1, w2.ID, constants.AffiliateWithdrawActionPay, ""); err != nil {
			t.Fatalf("pay w2: %v", err)
		}
		dash, _ := svc.GetUserDashboard(user.ID)
		if dash.WithdrawnCommission.String() != "4.00" || dash.AvailableCommission.String() != "1.00" {
			t.Fatalf("expected withdrawn=4.00 available=1.00 (total 5.00), got %+v", dash)
		}
	})
}

func TestPR04TwoStageCapsRefundQuotaReleaseAndPayRetainsUsage(t *testing.T) {
	_, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "pr04-partner@example.com")
	buyer := createAffiliateTestUser(t, db, "pr04-buyer@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "PR04CAP1", constants.AffiliateProfileStatusActive)
	if err := db.Model(&affiliatedomain.Profile{}).Where("id = ?", profile.ID).Updates(map[string]any{
		"commission_rate_percent":     amountOf("12"),
		"order_commission_cap_amount": amountOf("30"),
		"commission_cap_amount":       amountOf("50"),
		"rate_note":                   "VIP partner note",
	}).Error; err != nil {
		t.Fatalf("update profile cap: %v", err)
	}

	cat := categorydomain.Category{Slug: "pr04-cat", NameJSON: jsonmap.JSON{"en-US": "Cat"}}
	_ = db.Create(&cat).Error
	prod := productdomain.Product{CategoryID: cat.ID, Slug: "pr04-prod", TitleJSON: jsonmap.JSON{"en-US": "Prod"}, PriceAmount: amountOf("500"), IsActive: true, AffiliateRatePercent: ratePtr("5")}
	_ = db.Create(&prod).Error

	settings := settingsapp.NewService(memorysettings.New())
	_, _ = settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled: true, CommissionRate: 5, ConfirmDays: 0, MinWithdrawAmount: 1, WithdrawChannels: []string{"usdt"},
	})
	orderRepo := ordergormstore.New(db, "test-secret")
	svc := affiliateapp.NewService(store, userstore.New(db), orderRepo, productgormstore.NewProductStore(db), nil, settings)
	svc.SetOrderTxRunner(testOrderTxRunner{orders: orderRepo})

	ord1 := orderdomain.Order{
		OrderNo: "PR04-O1", UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY",
		OriginalAmount: amountOf("500"), TotalAmount: amountOf("500"), AffiliateProfileID: &profile.ID, AffiliateCode: profile.AffiliateCode,
		Items: []orderdomain.OrderItem{{ProductID: prod.ID, TitleJSON: jsonmap.JSON{"en-US": "Prod"}, Quantity: 1, UnitPrice: amountOf("500"), TotalPrice: amountOf("500")}},
	}
	_ = db.Create(&ord1).Error
	if err := svc.HandleOrderPaid(ord1.ID); err != nil {
		t.Fatalf("HandleOrderPaid ord1: %v", err)
	}
	comm1, _ := store.GetCommissionByOrderAndProfile(ord1.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
	if comm1 == nil || comm1.CommissionAmount.String() != "30.00" || comm1.RatePercent.String() != "12.00" || comm1.RateSource != "profile" {
		t.Fatalf("expected capped 30.00 @ 12%% profile, got %+v", comm1)
	}
	if comm1.CommissionSnapshot == nil || comm1.CommissionSnapshot.UncappedTotal.String() != "60.00" || comm1.CommissionSnapshot.InitialCommission.String() != "30.00" {
		t.Fatalf("expected snapshot uncapped=60 initial=30, got %+v", comm1.CommissionSnapshot)
	}

	ord1.RefundedAmount = amountOf("250")
	ord1.Status = constants.OrderStatusPartiallyRefunded
	_ = db.Model(&ord1).Updates(map[string]any{"refunded_amount": ord1.RefundedAmount, "status": ord1.Status}).Error
	if err := svc.ReconcileOrderCommission(store, &ord1, "half_refund"); err != nil {
		t.Fatalf("reconcile ord1: %v", err)
	}
	comm1, _ = store.GetCommissionByOrderAndProfile(ord1.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
	if comm1.CommissionAmount.String() != "15.00" {
		t.Fatalf("expected proportional capped refund target 15.00, got %s", comm1.CommissionAmount.String())
	}

	ord2 := orderdomain.Order{
		OrderNo: "PR04-O2", UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY",
		OriginalAmount: amountOf("500"), TotalAmount: amountOf("500"), AffiliateProfileID: &profile.ID, AffiliateCode: profile.AffiliateCode,
		Items: []orderdomain.OrderItem{{ProductID: prod.ID, TitleJSON: jsonmap.JSON{"en-US": "Prod"}, Quantity: 1, UnitPrice: amountOf("500"), TotalPrice: amountOf("500")}},
	}
	_ = db.Create(&ord2).Error
	if err := svc.HandleOrderPaid(ord2.ID); err != nil {
		t.Fatalf("HandleOrderPaid ord2: %v", err)
	}
	comm2, _ := store.GetCommissionByOrderAndProfile(ord2.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
	if comm2 == nil || comm2.CommissionAmount.String() != "30.00" {
		t.Fatalf("expected ord2 capped at 30.00 (remaining quota was 35.00), got %+v", comm2)
	}

	ord3 := orderdomain.Order{
		OrderNo: "PR04-O3", UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY",
		OriginalAmount: amountOf("500"), TotalAmount: amountOf("500"), AffiliateProfileID: &profile.ID, AffiliateCode: profile.AffiliateCode,
		Items: []orderdomain.OrderItem{{ProductID: prod.ID, TitleJSON: jsonmap.JSON{"en-US": "Prod"}, Quantity: 1, UnitPrice: amountOf("500"), TotalPrice: amountOf("500")}},
	}
	_ = db.Create(&ord3).Error
	if err := svc.HandleOrderPaid(ord3.ID); err != nil {
		t.Fatalf("HandleOrderPaid ord3: %v", err)
	}
	comm3, _ := store.GetCommissionByOrderAndProfile(ord3.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
	if comm3 == nil || comm3.CommissionAmount.String() != "5.00" {
		t.Fatalf("expected ord3 capped at remaining cumulative quota 5.00, got %+v", comm3)
	}

	wd, err := svc.ApplyWithdraw(promoter.ID, affiliateapp.WithdrawApplyInput{Amount: decimal.NewFromInt(45), Channel: "usdt", Account: "TRC20"})
	if err != nil {
		t.Fatalf("apply withdraw: %v", err)
	}
	ord2.RefundedAmount = amountOf("250")
	ord2.Status = constants.OrderStatusPartiallyRefunded
	_ = db.Model(&ord2).Updates(map[string]any{"refunded_amount": ord2.RefundedAmount, "status": ord2.Status}).Error
	if err := svc.ReconcileOrderCommission(store, &ord2, "frozen_refund"); err != nil {
		t.Fatalf("reconcile frozen ord2: %v", err)
	}
	dashBeforePay, err := svc.GetUserDashboard(promoter.ID)
	if err != nil || dashBeforePay.UsedCommissionQuota.String() != "35.00" {
		t.Fatalf("expected active usage 35.00 while 15.00 deferred deduct is pending, got %+v err=%v", dashBeforePay, err)
	}
	if _, err := svc.ReviewWithdraw(1, wd.ID, constants.AffiliateWithdrawActionPay, ""); err != nil {
		t.Fatalf("pay wd: %v", err)
	}
	dash, err := svc.GetUserDashboard(promoter.ID)
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if dash.UsedCommissionQuota.String() != "50.00" {
		t.Fatalf("expected pay clearing deferred deduct to retain full 50.00 usage, got %s", dash.UsedCommissionQuota.String())
	}

	pubMap := settingsintegration.EncodePublicAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled: true, CommissionRate: 10, ConfirmDays: 7, MinWithdrawAmount: 20, WithdrawChannels: []string{"usdt"},
	})
	if len(pubMap) != 5 {
		t.Fatalf("EncodePublicAffiliateSetting must return strictly 5 fields, got %d: %+v", len(pubMap), pubMap)
	}
	for _, key := range []string{"enabled", "commission_rate", "confirm_days", "min_withdraw_amount", "withdraw_channels"} {
		if _, ok := pubMap[key]; !ok {
			t.Fatalf("missing public affiliate key %q", key)
		}
	}
}

func TestPR04AdminConfigTriStateRBACAndAuditLog(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&auditlogdomain.AuthzAuditLog{}); err != nil {
		t.Fatalf("migrate audit log: %v", err)
	}
	authzSvc, err := authz.NewService(db)
	if err != nil {
		t.Fatalf("authz service: %v", err)
	}
	if err := authzSvc.BootstrapBuiltinRoles(); err != nil {
		t.Fatalf("bootstrap roles: %v", err)
	}
	_ = authzSvc.SetAdminRoles(201, []string{"finance"})
	_ = authzSvc.SetAdminRoles(202, []string{"operations"})

	for _, tc := range []struct {
		adminID uint
		method  string
		path    string
		want    bool
	}{
		{201, "GET", "/admin/affiliates/users", true},
		{201, "PATCH", "/admin/affiliates/users/1/config", true},
		{201, "PATCH", "/admin/affiliates/users/batch-config", true},
		{202, "GET", "/admin/affiliates/users", true},
		{202, "PATCH", "/admin/affiliates/users/1/config", false},
		{202, "PATCH", "/admin/affiliates/users/batch-config", false},
	} {
		ok, err := authzSvc.EnforceAdmin(tc.adminID, tc.path, tc.method)
		if err != nil || ok != tc.want {
			t.Fatalf("rbac admin=%d %s %s = (%v, %v), want %v", tc.adminID, tc.method, tc.path, ok, err, tc.want)
		}
	}

	u1 := createAffiliateTestUser(t, db, "pr04-adm1@example.com")
	u2 := createAffiliateTestUser(t, db, "pr04-adm2@example.com")
	p1 := createAffiliateTestProfile(t, db, u1.ID, "ADM001", constants.AffiliateProfileStatusActive)
	p2 := createAffiliateTestProfile(t, db, u2.ID, "ADM002", constants.AffiliateProfileStatusActive)

	auditSvc := auditlogapp.NewAuthzService(auditlogstore.NewAuthzStore(db))
	handler := affiliatetransport.NewAdminHandler(svc)
	handler.SetAuditRecorder(auditSvc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_id", uint(201))
		c.Set("username", "finance_admin")
		c.Next()
	})
	affiliatetransport.RegisterAdminRoutes(r.Group("/api/v1/admin"), handler)

	doPatch := func(path string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	w1 := doPatch(fmt.Sprintf("/api/v1/admin/affiliates/users/%d/config", p1.ID), `{"commission_rate_percent":12,"commission_cap_amount":"50.00","order_commission_cap_amount":30,"rate_note":"VIP"}`)
	if w1.Code != http.StatusOK {
		t.Fatalf("single config PATCH status=%d body=%s", w1.Code, w1.Body.String())
	}
	w2 := doPatch(fmt.Sprintf("/api/v1/admin/affiliates/users/%d/config", p1.ID), `{"commission_rate_percent":null}`)
	if w2.Code != http.StatusOK {
		t.Fatalf("clear rate PATCH status=%d body=%s", w2.Code, w2.Body.String())
	}
	var refreshed affiliatedomain.Profile
	_ = db.First(&refreshed, p1.ID).Error
	if refreshed.CommissionRatePercent != nil || refreshed.CommissionCapAmount == nil || refreshed.CommissionCapAmount.String() != "50.00" {
		t.Fatalf("expected rate cleared while cap preserved, got %+v", refreshed)
	}

	wBatch := doPatch("/api/v1/admin/affiliates/users/batch-config", fmt.Sprintf(`{"profile_ids":[%d,%d],"commission_rate_percent":12}`, p1.ID, p2.ID))
	if wBatch.Code != http.StatusOK {
		t.Fatalf("batch config PATCH status=%d body=%s", wBatch.Code, wBatch.Body.String())
	}
	wBad := doPatch(fmt.Sprintf("/api/v1/admin/affiliates/users/%d/config", p1.ID), `{"commission_rate_percent":101}`)
	var badResp struct {
		StatusCode int `json:"status_code"`
	}
	_ = json.Unmarshal(wBad.Body.Bytes(), &badResp)
	if badResp.StatusCode == 0 {
		t.Fatalf("expected validation error for rate 101, got %s", wBad.Body.String())
	}

	var auditCount int64
	_ = db.Model(&auditlogdomain.AuthzAuditLog{}).Where("action IN ?", []string{"affiliate_profile_config_update", "affiliate_profile_config_batch_update"}).Count(&auditCount).Error
	if auditCount != 3 {
		t.Fatalf("expected 3 audit log records, got %d", auditCount)
	}
}

func TestPR04PostgresConcurrentCumulativeCapNoOverIssue(t *testing.T) {
	db, cleanup := openPostgresTestSchema(t, "pr04_cap_conc")
	defer cleanup()
	if err := db.AutoMigrate(
		&userdomain.User{},
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("migrate pg: %v", err)
	}

	promoter := createAffiliateTestUser(t, db, "pg-cap-partner@example.com")
	buyer := createAffiliateTestUser(t, db, "pg-cap-buyer@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "PGCAP12", constants.AffiliateProfileStatusActive)
	_ = db.Model(&affiliatedomain.Profile{}).Where("id = ?", profile.ID).Updates(map[string]any{
		"commission_rate_percent":     amountOf("12"),
		"order_commission_cap_amount": amountOf("30"),
		"commission_cap_amount":       amountOf("50"),
	}).Error

	cat := categorydomain.Category{Slug: "pg-cap-cat", NameJSON: jsonmap.JSON{"en-US": "Cat"}}
	_ = db.Create(&cat).Error
	prod := productdomain.Product{CategoryID: cat.ID, Slug: "pg-cap-prod", TitleJSON: jsonmap.JSON{"en-US": "Prod"}, PriceAmount: amountOf("500"), IsActive: true}
	_ = db.Create(&prod).Error

	settings := settingsapp.NewService(memorysettings.New())
	_, _ = settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 5, ConfirmDays: 0})
	store := affiliategormstore.New(db)
	orderRepo := ordergormstore.New(db, "test-secret")
	svc := affiliateapp.NewService(store, userstore.New(db), orderRepo, productgormstore.NewProductStore(db), nil, settings)
	svc.SetOrderTxRunner(testOrderTxRunner{orders: orderRepo})

	orderIDs := make([]uint, 10)
	for i := 0; i < 10; i++ {
		ord := orderdomain.Order{
			OrderNo: fmt.Sprintf("PG-CAP-%02d", i), UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY",
			OriginalAmount: amountOf("500"), TotalAmount: amountOf("500"), AffiliateProfileID: &profile.ID, AffiliateCode: profile.AffiliateCode,
			Items: []orderdomain.OrderItem{{ProductID: prod.ID, TitleJSON: jsonmap.JSON{"en-US": "Prod"}, Quantity: 1, UnitPrice: amountOf("500"), TotalPrice: amountOf("500")}},
		}
		if err := db.Create(&ord).Error; err != nil {
			t.Fatalf("create order %d: %v", i, err)
		}
		orderIDs[i] = ord.ID
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, len(orderIDs))
	for _, oid := range orderIDs {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			<-start
			if err := svc.HandleOrderPaid(id); err != nil {
				errs <- err
			}
		}(oid)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent HandleOrderPaid failed: %v", err)
	}

	usage, err := store.SumActiveCommissionUsageByProfile(profile.ID)
	if err != nil {
		t.Fatalf("sum usage: %v", err)
	}
	if usage.StringFixed(2) != "50.00" {
		t.Fatalf("expected exact cumulative cap 50.00 with zero over-issue, got %s", usage.StringFixed(2))
	}
}

func TestPR04PerfPostgresCapLockThroughput(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("RUN_AFFILIATE_PERF not set")
	}
	db, cleanup := openPostgresTestSchema(t, "pr04_perf")
	defer cleanup()
	if err := db.AutoMigrate(
		&userdomain.User{},
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("migrate pg: %v", err)
	}

	buyer := createAffiliateTestUser(t, db, "perf-cap-buyer@example.com")
	cat := categorydomain.Category{Slug: "perf-cap-cat", NameJSON: jsonmap.JSON{"en-US": "Cat"}}
	_ = db.Create(&cat).Error
	prod := productdomain.Product{CategoryID: cat.ID, Slug: "perf-cap-prod", TitleJSON: jsonmap.JSON{"en-US": "Prod"}, PriceAmount: amountOf("500"), IsActive: true}
	_ = db.Create(&prod).Error

	settings := settingsapp.NewService(memorysettings.New())
	_, _ = settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 5, ConfirmDays: 0})
	store := affiliategormstore.New(db)
	orderRepo := ordergormstore.New(db, "test-secret")
	svc := affiliateapp.NewService(store, userstore.New(db), orderRepo, productgormstore.NewProductStore(db), nil, settings)
	svc.SetOrderTxRunner(testOrderTxRunner{orders: orderRepo})

	runBurst := func(label string, capped bool) {
		var durations []time.Duration
		for round := 0; round < 5; round++ {
			pUser := createAffiliateTestUser(t, db, fmt.Sprintf("perf-%s-%d@example.com", label, round))
			prof := createAffiliateTestProfile(t, db, pUser.ID, fmt.Sprintf("P%s%d", strings.ToUpper(label[:2]), round), constants.AffiliateProfileStatusActive)
			if capped {
				_ = db.Model(&affiliatedomain.Profile{}).Where("id = ?", prof.ID).Updates(map[string]any{
					"commission_rate_percent":     amountOf("12"),
					"order_commission_cap_amount": amountOf("30"),
					"commission_cap_amount":       amountOf("50"),
				}).Error
			} else {
				_ = db.Model(&affiliatedomain.Profile{}).Where("id = ?", prof.ID).Updates(map[string]any{
					"commission_rate_percent": amountOf("12"),
				}).Error
			}
			oids := make([]uint, 10)
			for i := 0; i < 10; i++ {
				ord := orderdomain.Order{
					OrderNo: fmt.Sprintf("PERF-%s-%d-%d", label, round, i), UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY",
					OriginalAmount: amountOf("500"), TotalAmount: amountOf("500"), AffiliateProfileID: &prof.ID, AffiliateCode: prof.AffiliateCode,
					Items: []orderdomain.OrderItem{{ProductID: prod.ID, TitleJSON: jsonmap.JSON{"en-US": "Prod"}, Quantity: 1, UnitPrice: amountOf("500"), TotalPrice: amountOf("500")}},
				}
				_ = db.Create(&ord).Error
				oids[i] = ord.ID
			}
			start := make(chan struct{})
			var wg sync.WaitGroup
			var mu sync.Mutex
			errs := make(chan error, 10)
			for _, oid := range oids {
				wg.Add(1)
				go func(id uint) {
					defer wg.Done()
					<-start
					t0 := time.Now()
					if err := svc.HandleOrderPaid(id); err != nil {
						errs <- err
						return
					}
					dt := time.Since(t0)
					mu.Lock()
					durations = append(durations, dt)
					mu.Unlock()
				}(oid)
			}
			close(start)
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Fatalf("%s round %d err: %v", label, round, err)
			}
			if capped {
				usage, _ := store.SumActiveCommissionUsageByProfile(prof.ID)
				if usage.StringFixed(2) != "50.00" {
					t.Fatalf("capped round %d over/under issued: %s", round, usage.StringFixed(2))
				}
			}
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		var total time.Duration
		for _, d := range durations {
			total += d
		}
		avg := float64(total.Microseconds()) / float64(len(durations)) / 1000.0
		p50 := float64(durations[len(durations)/2].Microseconds()) / 1000.0
		p95 := float64(durations[int(float64(len(durations)-1)*0.95)].Microseconds()) / 1000.0
		t.Logf("PR04_PERF path=%s n=%d avg=%.2fms p50=%.2fms p95=%.2fms", label, len(durations), avg, p50, p95)
		if capped && avg > 30.0 {
			t.Fatalf("capped avg %.2fms exceeded 30ms threshold", avg)
		}
	}

	runBurst("uncapped", false)
	runBurst("capped", true)
}

func TestPR06BackfillMigrationThreeTableFilterAndNoLockReferrer(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(
		&settingsstore.SettingRecord{},
		&orderdomain.Order{},
		&affiliatedomain.Referral{},
		&affiliatedomain.Commission{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := gormdb.DB
	gormdb.DB = db
	t.Cleanup(func() { gormdb.DB = prevDB })

	pUserA := createAffiliateTestUser(t, db, "bf-promoa@example.com")
	pUserB := createAffiliateTestUser(t, db, "bf-promob@example.com")
	pUserDel := createAffiliateTestUser(t, db, "bf-promodel@example.com")
	profA := createAffiliateTestProfile(t, db, pUserA.ID, "BFA001", constants.AffiliateProfileStatusActive)
	profB := createAffiliateTestProfile(t, db, pUserB.ID, "BFB002", constants.AffiliateProfileStatusActive)
	profDel := createAffiliateTestProfile(t, db, pUserDel.ID, "BFDEL3", constants.AffiliateProfileStatusActive)

	custValid := createAffiliateTestUser(t, db, "bf-valid@example.com")
	custReseller := createAffiliateTestUser(t, db, "bf-reseller@example.com")
	custRejected := createAffiliateTestUser(t, db, "bf-rejected@example.com")
	custDelOrder := createAffiliateTestUser(t, db, "bf-delord@example.com")
	custDelComm := createAffiliateTestUser(t, db, "bf-delcomm@example.com")
	custDelProf := createAffiliateTestUser(t, db, "bf-delprof@example.com")
	custExisting := createAffiliateTestUser(t, db, "bf-existing@example.com")

	earlyPaid := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)
	latePaid := time.Date(2025, 2, 10, 12, 0, 0, 0, time.UTC)
	delAt := time.Now()
	resID := uint(88)

	_ = db.Create(&affiliatedomain.Referral{
		AffiliateProfileID: profB.ID, ReferredUserID: custExisting.ID, AffiliateCode: profB.AffiliateCode,
		Source: affiliatedomain.ReferralSourceRegister, CreatedAt: earlyPaid,
	}).Error

	seedOrderComm := func(no string, uid uint, pid uint, paidAt *time.Time, res *uint, ordDel, commDel bool, status string) {
		ord := orderdomain.Order{OrderNo: no, UserID: uid, Status: constants.OrderStatusPaid, Currency: "CNY", PaidAt: paidAt, ResellerID: res}
		_ = db.Create(&ord).Error
		if ordDel {
			_ = db.Model(&ord).Update("deleted_at", &delAt).Error
		}
		comm := affiliatedomain.Commission{AffiliateProfileID: pid, OrderID: ord.ID, CommissionType: "order", CommissionAmount: amountOf("10"), Status: status}
		_ = db.Create(&comm).Error
		if commDel {
			_ = db.Model(&comm).Update("deleted_at", &delAt).Error
		}
	}

	seedOrderComm("BF-VALID-2", custValid.ID, profB.ID, &latePaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-VALID-1", custValid.ID, profA.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-GUEST", 0, profA.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-RESELLER", custReseller.ID, profA.ID, &earlyPaid, &resID, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-REJECTED", custRejected.ID, profA.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusRejected)
	seedOrderComm("BF-SELF", pUserA.ID, profA.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-DELORD", custDelOrder.ID, profA.ID, &earlyPaid, nil, true, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-DELCOMM", custDelComm.ID, profA.ID, &earlyPaid, nil, false, true, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-DELPROF", custDelProf.ID, profDel.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	seedOrderComm("BF-EXIST", custExisting.ID, profA.ID, &earlyPaid, nil, false, false, constants.AffiliateCommissionStatusAvailable)
	_ = db.Model(&affiliatedomain.Profile{}).Where("id = ?", profDel.ID).Update("deleted_at", &delAt).Error

	if err := migrations.EnsureAffiliateReferralsBackfillMigration(); err != nil {
		t.Fatalf("backfill run 1: %v", err)
	}
	if err := migrations.EnsureAffiliateReferralsBackfillMigration(); err != nil {
		t.Fatalf("backfill run 2 (idempotent): %v", err)
	}

	var allRefs []affiliatedomain.Referral
	_ = db.Order("referred_user_id ASC").Find(&allRefs).Error
	if len(allRefs) != 2 {
		t.Fatalf("expected exactly 2 referrals (existing + custValid), got %d: %+v", len(allRefs), allRefs)
	}
	gotValid, _ := store.GetReferralByReferredUserID(custValid.ID)
	if gotValid == nil || gotValid.AffiliateProfileID != profA.ID || gotValid.Source != affiliatedomain.ReferralSourceBackfill || !gotValid.CreatedAt.UTC().Equal(earlyPaid) {
		t.Fatalf("unexpected backfilled referral for custValid: %+v", gotValid)
	}
	gotExisting, _ := store.GetReferralByReferredUserID(custExisting.ID)
	if gotExisting == nil || gotExisting.AffiliateProfileID != profB.ID || gotExisting.Source != affiliatedomain.ReferralSourceRegister {
		t.Fatalf("backfill must not overwrite existing formal referral: %+v", gotExisting)
	}

	createAffiliateTestClick(t, db, profB.ID, "vk-bf-override", time.Now())
	pid, code, err := svc.ResolveOrderAffiliateSnapshot(custValid.ID, "", "vk-bf-override", "")
	if err != nil || pid == nil || *pid != profB.ID || code != profB.AffiliateCode {
		t.Fatalf("backfill referral must NOT lock_referrer; expected click override to profB, got pid=%v code=%s err=%v", pid, code, err)
	}
}

func TestPR06FormalBindingLocksReferrerAndCrossPromoterIsolation(t *testing.T) {
	svc, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&affiliatedomain.Referral{},
		&affiliatedomain.Commission{},
		&auditlogdomain.AuthzAuditLog{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	pUserA := createAffiliateTestUser(t, db, "lock-promoa@example.com")
	pUserB := createAffiliateTestUser(t, db, "lock-promob@example.com")
	buyer := createAffiliateTestUser(t, db, "lock-buyer@example.com")
	profA := createAffiliateTestProfile(t, db, pUserA.ID, "LOCKA1", constants.AffiliateProfileStatusActive)
	profB := createAffiliateTestProfile(t, db, pUserB.ID, "LOCKB2", constants.AffiliateProfileStatusActive)

	createAffiliateTestClick(t, db, profA.ID, "vk-buyer-self", time.Now())
	if err := svc.BindReferralOnRegister(pUserA.ID, profB.AffiliateCode, "vk-buyer-self"); err != nil {
		t.Fatalf("self-referral bind err: %v", err)
	}
	var selfCount int64
	_ = db.Model(&affiliatedomain.Referral{}).Where("referred_user_id = ?", pUserA.ID).Count(&selfCount).Error
	if selfCount != 0 {
		t.Fatalf("click self-referral must stop without falling back to profB")
	}

	createAffiliateTestClick(t, db, profA.ID, "vk-reg-buyer", time.Now())
	if err := svc.BindReferralOnRegister(buyer.ID, profB.AffiliateCode, "vk-reg-buyer"); err != nil {
		t.Fatalf("BindReferralOnRegister: %v", err)
	}
	createAffiliateTestClick(t, db, profB.ID, "vk-later-b", time.Now())
	pid, code, err := svc.ResolveOrderAffiliateSnapshot(buyer.ID, profB.AffiliateCode, "vk-later-b", "")
	if err != nil || pid == nil || *pid != profA.ID || code != profA.AffiliateCode {
		t.Fatalf("formal register binding must lock referrer to profA, got pid=%v code=%s err=%v", pid, code, err)
	}

	oA := orderdomain.Order{OrderNo: "ISO-A", UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY", AffiliateProfileID: &profA.ID}
	oB := orderdomain.Order{OrderNo: "ISO-B", UserID: buyer.ID, Status: constants.OrderStatusPaid, Currency: "CNY", AffiliateProfileID: &profB.ID}
	_ = db.Create(&oA).Error
	_ = db.Create(&oB).Error
	_ = db.Create(&affiliatedomain.Commission{AffiliateProfileID: profA.ID, OrderID: oA.ID, CommissionType: "order", CommissionAmount: amountOf("12"), Status: constants.AffiliateCommissionStatusAvailable}).Error
	_ = db.Create(&affiliatedomain.Commission{AffiliateProfileID: profB.ID, OrderID: oB.ID, CommissionType: "order", CommissionAmount: amountOf("88"), Status: constants.AffiliateCommissionStatusAvailable}).Error

	listA, totalA, err := svc.ListUserReferrals(pUserA.ID, 1, 20, "all")
	if err != nil || totalA != 1 || len(listA) != 1 {
		t.Fatalf("listA: total=%d rows=%+v err=%v", totalA, listA, err)
	}
	if listA[0].UserLabel != "lo***@example.com" || !listA[0].Converted || listA[0].ValidOrderCount != 1 || listA[0].TotalCommission.String() != "12.00" {
		t.Fatalf("listA unexpected row: %+v", listA[0])
	}
	listB, totalB, err := svc.ListUserReferrals(pUserB.ID, 1, 20, "all")
	if err != nil || totalB != 0 || len(listB) != 0 {
		t.Fatalf("promoter B must not see promoter A's referred customer: total=%d rows=%+v err=%v", totalB, listB, err)
	}

	authzSvc, _ := authz.NewService(db)
	_ = authzSvc.BootstrapBuiltinRoles()
	_ = authzSvc.SetAdminRoles(301, []string{"support"})
	_ = authzSvc.SetAdminRoles(302, []string{"finance"})
	_ = authzSvc.SetAdminRoles(303, []string{"operations"})
	for _, tc := range []struct {
		id     uint
		method string
		path   string
		want   bool
	}{
		{301, "GET", "/admin/users/1/affiliate-referrer", true},
		{301, "PUT", "/admin/users/1/affiliate-referrer", true},
		{302, "GET", "/admin/affiliates/users/1/referrals", true},
		{303, "GET", "/admin/affiliates/users/1/referrals", true},
		{302, "PUT", "/admin/users/1/affiliate-referrer", false},
	} {
		ok, err := authzSvc.EnforceAdmin(tc.id, tc.path, tc.method)
		if err != nil || ok != tc.want {
			t.Fatalf("rbac %d %s %s = (%v,%v), want %v", tc.id, tc.method, tc.path, ok, err, tc.want)
		}
	}

	auditSvc := auditlogapp.NewAuthzService(auditlogstore.NewAuthzStore(db))
	handler := affiliatetransport.NewAdminHandler(svc)
	handler.SetAuditRecorder(auditSvc)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("admin_id", uint(301))
		c.Set("username", "support_admin")
		c.Next()
	})
	affiliatetransport.RegisterAdminRoutes(r.Group("/api/v1/admin"), handler)

	putRef := func(uid uint, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/admin/users/%d/affiliate-referrer", uid), bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	wBind := putRef(buyer.ID, fmt.Sprintf(`{"affiliate_code":"%s"}`, profB.AffiliateCode))
	if wBind.Code != http.StatusOK || !strings.Contains(wBind.Body.String(), `"source":"admin_bind"`) {
		t.Fatalf("admin bind failed: %d %s", wBind.Code, wBind.Body.String())
	}
	pidAfter, _, _ := svc.ResolveOrderAffiliateSnapshot(buyer.ID, "", "", "")
	if pidAfter == nil || *pidAfter != profB.ID {
		t.Fatalf("admin_bind must lock referrer to profB, got %v", pidAfter)
	}
	wUnbind := putRef(buyer.ID, `{"affiliate_code":""}`)
	if wUnbind.Code != http.StatusOK {
		t.Fatalf("admin unbind failed: %d %s", wUnbind.Code, wUnbind.Body.String())
	}
	var afterUnbind int64
	_ = db.Model(&affiliatedomain.Referral{}).Where("referred_user_id = ?", buyer.ID).Count(&afterUnbind).Error
	if afterUnbind != 0 {
		t.Fatalf("unbind must hard-delete referral row, count=%d", afterUnbind)
	}
	var auditCount int64
	_ = db.Model(&auditlogdomain.AuthzAuditLog{}).Where("action = ?", "admin_user_affiliate_referrer_update").Count(&auditCount).Error
	if auditCount != 2 {
		t.Fatalf("expected 2 support referrer audit logs, got %d", auditCount)
	}
}

func TestPR06PerfPostgresListUserReferrals10kAndExplain(t *testing.T) {
	if os.Getenv("RUN_AFFILIATE_PERF") != "1" {
		t.Skip("RUN_AFFILIATE_PERF not set")
	}
	db, cleanup := openPostgresTestSchema(t, "pr06_perf")
	defer cleanup()
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Referral{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("migrate pg: %v", err)
	}

	promoter := createAffiliateTestUser(t, db, "perf-ref-promo@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "PRFREF1", constants.AffiliateProfileStatusActive)
	otherPromoter := createAffiliateTestUser(t, db, "perf-ref-other@example.com")
	otherProfile := createAffiliateTestProfile(t, db, otherPromoter.ID, "PRFREF2", constants.AffiliateProfileStatusActive)

	if err := db.Exec(`
		INSERT INTO users (email, password_hash, display_name, status, created_at, updated_at)
		SELECT 'ref_u_' || g || '@example.com', 'hash', 'User ' || g, 'active', NOW() - (g || ' minutes')::interval, NOW()
		FROM generate_series(1, 10000) AS g
	`).Error; err != nil {
		t.Fatalf("seed 10k users: %v", err)
	}
	if err := db.Exec(`
		INSERT INTO affiliate_referrals (affiliate_profile_id, referred_user_id, affiliate_code, source, created_at)
		SELECT ?, u.id, ?, 'register', u.created_at
		FROM users u
		WHERE u.email LIKE 'ref_u_%'
	`, profile.ID, profile.AffiliateCode).Error; err != nil {
		t.Fatalf("seed 10k referrals: %v", err)
	}
	if err := db.Exec(`
		INSERT INTO affiliate_referrals (affiliate_profile_id, referred_user_id, affiliate_code, source, created_at)
		SELECT ?, u.id, ?, 'register', NOW()
		FROM users u
		WHERE u.id = ?
	`, otherProfile.ID, otherProfile.AffiliateCode, promoter.ID).Error; err != nil {
		t.Fatalf("seed other referral: %v", err)
	}
	if err := db.Exec(`
		INSERT INTO orders (order_no, user_id, status, currency, original_amount, total_amount, affiliate_profile_id, affiliate_code, created_at, updated_at)
		SELECT 'PR06-O-' || g,
		       (SELECT id FROM users WHERE email = 'ref_u_' || ((g % 5000) + 1) || '@example.com'),
		       'paid', 'CNY', 100, 100, ?, ?, NOW(), NOW()
		FROM generate_series(1, 50000) AS g
	`, profile.ID, profile.AffiliateCode).Error; err != nil {
		t.Fatalf("seed 50k orders: %v", err)
	}
	if err := db.Exec(`
		INSERT INTO affiliate_commissions (affiliate_profile_id, order_id, commission_type, base_amount, rate_percent, commission_amount, deferred_refund_deduct, status, created_at, updated_at)
		SELECT ?, o.id, 'order', 100, 12, 12, 0, 'available', NOW(), NOW()
		FROM orders o
		WHERE o.order_no LIKE 'PR06-O-%'
	`, profile.ID).Error; err != nil {
		t.Fatalf("seed 50k commissions: %v", err)
	}
	_ = db.Exec("VACUUM ANALYZE users, affiliate_referrals, orders, affiliate_commissions").Error

	var planLines []string
	if err := db.Raw(`
		EXPLAIN SELECT r.id, r.affiliate_profile_id, r.referred_user_id, r.affiliate_code, r.source, r.created_at
		FROM affiliate_referrals AS r
		INNER JOIN users u ON u.id = r.referred_user_id AND u.deleted_at IS NULL
		WHERE r.affiliate_profile_id = ?
		ORDER BY r.created_at DESC, r.id DESC
		LIMIT 20 OFFSET 0
	`, profile.ID).Scan(&planLines).Error; err != nil {
		t.Fatalf("explain: %v", err)
	}
	planText := strings.Join(planLines, "\n")
	t.Logf("PR06_EXPLAIN:\n%s", planText)
	if !strings.Contains(planText, "idx_affiliate_referrals_profile_created") {
		t.Fatalf("expected index scan on idx_affiliate_referrals_profile_created, got:\n%s", planText)
	}
	if strings.Contains(planText, "Seq Scan on affiliate_referrals") {
		t.Fatalf("unexpected seq scan on affiliate_referrals:\n%s", planText)
	}

	settings := settingsapp.NewService(memorysettings.New())
	svc := affiliateapp.NewService(affiliategormstore.New(db), userstore.New(db), staticOrderReader{}, nil, nil, settings)

	for _, status := range []string{"all", "converted", "unconverted"} {
		if _, _, err := svc.ListUserReferrals(promoter.ID, 1, 20, status); err != nil {
			t.Fatalf("warmup ListUserReferrals(%s): %v", status, err)
		}
		durations := make([]time.Duration, 0, 15)
		for i := 0; i < 15; i++ {
			t0 := time.Now()
			rows, total, err := svc.ListUserReferrals(promoter.ID, (i%5)+1, 20, status)
			dt := time.Since(t0)
			if err != nil {
				t.Fatalf("ListUserReferrals(%s): %v", status, err)
			}
			if total == 0 || len(rows) == 0 {
				t.Fatalf("ListUserReferrals(%s) empty: total=%d rows=%d", status, total, len(rows))
			}
			durations = append(durations, dt)
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p50 := float64(durations[len(durations)/2].Microseconds()) / 1000.0
		p95 := float64(durations[int(float64(len(durations)-1)*0.95)].Microseconds()) / 1000.0
		t.Logf("PR06_PERF status=%s n=%d p50=%.2fms p95=%.2fms", status, len(durations), p50, p95)
		if p95 > 80.0 {
			t.Fatalf("PR06_PERF status=%s p95=%.2fms exceeded 80ms threshold", status, p95)
		}
	}
}

func TestGate2AffiliateSecurityLockingAndEdgeCases(t *testing.T) {
	svc, db, store := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&orderdomain.Order{}, &affiliatedomain.Commission{}); err != nil {
		t.Fatalf("migrate orders/commissions: %v", err)
	}

	promoterA := createAffiliateTestUser(t, db, "g2-pa@example.com")
	promoterB := createAffiliateTestUser(t, db, "g2-pb@example.com")
	disabledUser := createAffiliateTestUser(t, db, "g2-disuser@example.com")
	buyer := createAffiliateTestUser(t, db, "g2-buyer@example.com")
	deletedBuyer := createAffiliateTestUser(t, db, "g2-delbuyer@example.com")

	profA := createAffiliateTestProfile(t, db, promoterA.ID, "G2PROMA1", constants.AffiliateProfileStatusActive)
	profB := createAffiliateTestProfile(t, db, promoterB.ID, "G2PROMB1", constants.AffiliateProfileStatusActive)
	profDisabledUser := createAffiliateTestProfile(t, db, disabledUser.ID, "G2DISUSR", constants.AffiliateProfileStatusActive)
	if err := db.Model(&userdomain.User{}).Where("id = ?", disabledUser.ID).Update("status", constants.UserStatusDisabled).Error; err != nil {
		t.Fatalf("disable user: %v", err)
	}

	if err := svc.BindReferralOnRegister(buyer.ID, profA.AffiliateCode, ""); err != nil {
		t.Fatalf("bind buyer to A: %v", err)
	}
	if err := svc.BindReferralOnRegister(deletedBuyer.ID, profA.AffiliateCode, ""); err != nil {
		t.Fatalf("bind deletedBuyer to A: %v", err)
	}
	if err := db.Delete(&deletedBuyer).Error; err != nil {
		t.Fatalf("soft delete buyer: %v", err)
	}

	rows, total, err := svc.ListUserReferrals(promoterA.ID, 1, 20, "all")
	if err != nil {
		t.Fatalf("ListUserReferrals: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("soft-deleted referred user must be excluded: total=%d len=%d", total, len(rows))
	}
	statsMap, err := store.GetProfileStatsBatch([]uint{profA.ID})
	if err != nil {
		t.Fatalf("GetProfileStatsBatch: %v", err)
	}
	if statsMap[profA.ID].ReferralCount != 1 {
		t.Fatalf("expected ReferralCount=1 excluding soft-deleted user, got %d", statsMap[profA.ID].ReferralCount)
	}

	if _, _, err := svc.ListUserReferrals(promoterA.ID, 1, 20, "bogus"); !errors.Is(err, affiliateapp.ErrReferralStatusInvalid) {
		t.Fatalf("expected ErrReferralStatusInvalid for user referrals, got %v", err)
	}
	if _, _, err := svc.ListAdminProfileReferrals(profA.ID, 1, 20, "bogus"); !errors.Is(err, affiliateapp.ErrReferralStatusInvalid) {
		t.Fatalf("expected ErrReferralStatusInvalid for admin referrals, got %v", err)
	}

	if _, err := svc.SetAdminUserReferrer(buyer.ID, profDisabledUser.AffiliateCode); !errors.Is(err, affiliateapp.ErrCodeInvalid) {
		t.Fatalf("binding to disabled promoter user must fail with ErrCodeInvalid, got %v", err)
	}

	if err := svc.TrackClick(affiliateapp.TrackClickInput{
		AffiliateCode: profB.AffiliateCode,
		VisitorKey:    "vk-g2-b",
	}); err != nil {
		t.Fatalf("track click B: %v", err)
	}
	if err := db.Model(&affiliatedomain.Profile{}).Where("id = ?", profA.ID).Update("status", constants.AffiliateProfileStatusDisabled).Error; err != nil {
		t.Fatalf("disable profA: %v", err)
	}
	resolvedID, resolvedCode, err := svc.ResolveOrderAffiliateSnapshot(buyer.ID, profB.AffiliateCode, "vk-g2-b", "")
	if err != nil {
		t.Fatalf("ResolveOrderAffiliateSnapshot: %v", err)
	}
	if resolvedID != nil || resolvedCode != "" {
		t.Fatalf("disabled formal referrer must not fall through to click/code: got id=%v code=%q", resolvedID, resolvedCode)
	}

	if err := db.Delete(&profA).Error; err != nil {
		t.Fatalf("soft delete profA: %v", err)
	}
	refView, err := svc.GetAdminUserReferrer(buyer.ID)
	if err != nil {
		t.Fatalf("GetAdminUserReferrer with deleted profile: %v", err)
	}
	if refView == nil || refView.AffiliateProfileID != profA.ID || refView.AffiliateCode != profA.AffiliateCode || refView.ReferrerStatus != "deleted" {
		t.Fatalf("expected deleted-profile referrer view so support can inspect/unbind, got %+v", refView)
	}
	if _, err := svc.SetAdminUserReferrer(buyer.ID, ""); err != nil {
		t.Fatalf("unbind deleted profile referrer: %v", err)
	}
	afterUnbind, err := svc.GetAdminUserReferrer(buyer.ID)
	if err != nil || afterUnbind != nil {
		t.Fatalf("expected nil referrer after unbinding deleted profile, got %+v err=%v", afterUnbind, err)
	}
	resolvedAfterUnbind, resolvedCodeAfterUnbind, err := svc.ResolveOrderAffiliateSnapshot(buyer.ID, profB.AffiliateCode, "vk-g2-b", "")
	if err != nil || resolvedAfterUnbind == nil || *resolvedAfterUnbind != profB.ID || resolvedCodeAfterUnbind != profB.AffiliateCode {
		t.Fatalf("after unbinding deleted profile, click attribution should resume to profB: id=%v code=%q err=%v", resolvedAfterUnbind, resolvedCodeAfterUnbind, err)
	}
}

func TestGate2BackfillMigrationPostgresPaidAtNilFallback(t *testing.T) {
	db, cleanup := openPostgresTestSchema(t, "gate2_backfill")
	if db == nil {
		return
	}
	defer cleanup()
	if err := db.AutoMigrate(
		&settingsstore.SettingRecord{},
		&userdomain.User{},
		&orderdomain.Order{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.Referral{},
	); err != nil {
		t.Fatalf("migrate pg backfill schema: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "g2-pg-p@example.com")
	buyer := createAffiliateTestUser(t, db, "g2-pg-b@example.com")
	prof := createAffiliateTestProfile(t, db, promoter.ID, "G2PGBF01", constants.AffiliateProfileStatusActive)
	createdAt := time.Date(2026, 2, 10, 8, 30, 0, 0, time.UTC)
	ord := orderdomain.Order{
		OrderNo:            "G2-PG-NIL-PAID",
		UserID:             buyer.ID,
		Status:             constants.OrderStatusPaid,
		Currency:           "CNY",
		TotalAmount:        money.FromDecimal(decimal.NewFromInt(100)),
		AffiliateProfileID: &prof.ID,
		AffiliateCode:      prof.AffiliateCode,
		PaidAt:             nil,
		CreatedAt:          createdAt,
	}
	if err := db.Create(&ord).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	comm := affiliatedomain.Commission{
		AffiliateProfileID: prof.ID,
		OrderID:            ord.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		Status:             constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&comm).Error; err != nil {
		t.Fatalf("create commission: %v", err)
	}
	gormdb.DB = db
	if err := migrations.EnsureAffiliateReferralsBackfillMigration(); err != nil {
		t.Fatalf("EnsureAffiliateReferralsBackfillMigration on PG: %v", err)
	}
	var ref affiliatedomain.Referral
	if err := db.Where("referred_user_id = ?", buyer.ID).First(&ref).Error; err != nil {
		t.Fatalf("load backfilled referral on PG: %v", err)
	}
	if ref.Source != affiliatedomain.ReferralSourceBackfill || !ref.CreatedAt.UTC().Equal(createdAt) {
		t.Fatalf("unexpected PG backfill referral: %+v", ref)
	}
}
