package gormstore

import (
	"fmt"
	"testing"
	"time"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupAdminSearchRepositoryTest(t *testing.T) (*userstore.Store, *Store, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:admin_search_repo_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&userdomain.User{}, &externalidentitydomain.Identity{}, &orderdomain.Order{}, &orderdomain.OrderItem{}, &fulfillmentdomain.Fulfillment{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	return userstore.New(db), New(db, "test-guest-credential-secret-with-32-bytes"), db
}

func TestUserRepositoryListSupportsOAuthKeyword(t *testing.T) {
	userRepo, _, db := setupAdminSearchRepositoryTest(t)

	user1 := userdomain.User{Email: "telegram_6059928735@login.local", PasswordHash: "hash", DisplayName: "TG Buyer", Status: "active"}
	user2 := userdomain.User{Email: "normal@example.com", PasswordHash: "hash", DisplayName: "Normal User", Status: "active"}
	if err := db.Create(&user1).Error; err != nil {
		t.Fatalf("create user1 failed: %v", err)
	}
	if err := db.Create(&user2).Error; err != nil {
		t.Fatalf("create user2 failed: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user1.ID,
		Provider:       "telegram",
		ProviderUserID: "6059928735",
		Username:       "tg_demo_user",
	}).Error; err != nil {
		t.Fatalf("create oauth identity failed: %v", err)
	}

	users, total, err := userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, Keyword: "tg_demo_user"})
	if err != nil {
		t.Fatalf("list by username failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user1.ID {
		t.Fatalf("unexpected result by username: total=%d users=%+v", total, users)
	}

	users, total, err = userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, Keyword: "6059928735"})
	if err != nil {
		t.Fatalf("list by provider user id failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user1.ID {
		t.Fatalf("unexpected result by provider user id: total=%d users=%+v", total, users)
	}

	users, total, err = userRepo.List(usercontract.ListFilter{Page: 1, PageSize: 20, UserID: user2.ID})
	if err != nil {
		t.Fatalf("list by user id failed: %v", err)
	}
	if total != 1 || len(users) != 1 || users[0].ID != user2.ID {
		t.Fatalf("unexpected result by user id: total=%d users=%+v", total, users)
	}
}

func TestOrderRepositoryListAdminSupportsUserKeyword(t *testing.T) {
	_, orderRepo, db := setupAdminSearchRepositoryTest(t)

	user := userdomain.User{Email: "telegram_6059928735@login.local", PasswordHash: "hash", DisplayName: "TG Buyer", Status: "active"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user.ID,
		Provider:       "telegram",
		ProviderUserID: "6059928735",
		Username:       "tg_demo_user",
	}).Error; err != nil {
		t.Fatalf("create oauth identity failed: %v", err)
	}

	order := orderdomain.Order{
		OrderNo:   "DJ-ORDER-TG-001",
		UserID:    user.ID,
		Status:    "paid",
		Currency:  "USD",
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	rows, total, err := orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, UserKeyword: "tg_demo_user"})
	if err != nil {
		t.Fatalf("list orders by oauth username failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != order.ID {
		t.Fatalf("unexpected result by oauth username: total=%d rows=%+v", total, rows)
	}

	rows, total, err = orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, UserKeyword: "6059928735"})
	if err != nil {
		t.Fatalf("list orders by provider user id failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != order.ID {
		t.Fatalf("unexpected result by provider user id: total=%d rows=%+v", total, rows)
	}
}

func TestOrderRepositoryListAdminSupportsSplitChildOrderNo(t *testing.T) {
	_, orderRepo, db := setupAdminSearchRepositoryTest(t)

	now := time.Now().UTC()
	parent := orderdomain.Order{
		OrderNo:   "DJ202611290001",
		UserID:    101,
		Status:    "paid",
		Currency:  "CNY",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatalf("create parent order failed: %v", err)
	}
	otherParent := orderdomain.Order{
		OrderNo:   "DJ202611290002",
		UserID:    102,
		Status:    "paid",
		Currency:  "CNY",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(&otherParent).Error; err != nil {
		t.Fatalf("create other parent order failed: %v", err)
	}

	child1 := orderdomain.Order{
		OrderNo:   "DJ202611290001-01",
		ParentID:  &parent.ID,
		UserID:    101,
		Status:    "paid",
		Currency:  "CNY",
		CreatedAt: now,
		UpdatedAt: now,
	}
	child2 := orderdomain.Order{
		OrderNo:   "DJ202611290001-02",
		ParentID:  &parent.ID,
		UserID:    101,
		Status:    "paid",
		Currency:  "CNY",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(&child1).Error; err != nil {
		t.Fatalf("create child1 failed: %v", err)
	}
	if err := db.Create(&child2).Error; err != nil {
		t.Fatalf("create child2 failed: %v", err)
	}

	rows, total, err := orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, OrderNo: "DJ202611290001-01"})
	if err != nil {
		t.Fatalf("list orders by split child order_no failed: %v", err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != parent.ID {
		t.Fatalf("expected parent order %d when filtering by split child order_no, got total=%d rows=%+v", parent.ID, total, rows)
	}
	if len(rows[0].Children) != 2 {
		t.Fatalf("expected 2 preloaded children on parent order, got %d", len(rows[0].Children))
	}

	parentRows, parentTotal, err := orderRepo.ListAdmin(ordercontract.ListFilter{Page: 1, PageSize: 20, OrderNo: "DJ202611290001"})
	if err != nil {
		t.Fatalf("list orders by parent order_no failed: %v", err)
	}
	if parentTotal != 1 || len(parentRows) != 1 || parentRows[0].ID != parent.ID {
		t.Fatalf("expected parent order %d when filtering by parent order_no, got total=%d rows=%+v", parent.ID, parentTotal, parentRows)
	}
}
