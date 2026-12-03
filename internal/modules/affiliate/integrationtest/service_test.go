package integrationtest

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/bootstrap/database/migrations"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/testkit/memorysettings"

	"github.com/dujiao-next/internal/constants"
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

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(0, profileA.AffiliateCode, visitorKey)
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

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(0, profile.AffiliateCode, "visitor-key-not-found")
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

	profileID, code, err := svc.ResolveOrderAffiliateSnapshot(promoter.ID, "AFFF9999", "visitor-key-self")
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
	if err := db.AutoMigrate(&userdomain.User{}, &affiliatedomain.Profile{}, &affiliatedomain.Click{}); err != nil {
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
