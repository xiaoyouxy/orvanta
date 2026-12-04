package gormutil

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestJSONTextExprByDialectSQLite(t *testing.T) {
	got := JSONTextExprByDialect("sqlite", "title_json", "zh-CN")
	want := "json_extract(title_json, '$.\"zh-CN\"')"
	if got != want {
		t.Fatalf("sqlite json expr mismatch, want %s got %s", want, got)
	}
}

func TestJSONTextExprByDialectPostgres(t *testing.T) {
	got := JSONTextExprByDialect("postgres", "title_json", "zh-CN")
	want := "(title_json::jsonb ->> 'zh-CN')"
	if got != want {
		t.Fatalf("postgres json expr mismatch, want %s got %s", want, got)
	}
}

func TestJSONArrayLengthExprByDialect(t *testing.T) {
	if got, want := JSONArrayLengthExprByDialect("sqlite", "wholesale_prices"), "json_array_length(COALESCE(wholesale_prices, '[]'))"; got != want {
		t.Fatalf("sqlite json array length expr mismatch, want %s got %s", want, got)
	}
	if got, want := JSONArrayLengthExprByDialect("postgres", "wholesale_prices"), "jsonb_array_length(COALESCE(wholesale_prices::jsonb, '[]'::jsonb))"; got != want {
		t.Fatalf("postgres json array length expr mismatch, want %s got %s", want, got)
	}
}

func TestBuildLocalizedLikeCondition(t *testing.T) {
	condition, argCount := BuildLocalizedLikeCondition(nil, []string{"slug"}, []string{"title_json", "description_json"})
	if argCount != 7 {
		t.Fatalf("arg count want 7 got %d", argCount)
	}
	if !strings.Contains(condition, "slug LIKE ?") {
		t.Fatalf("condition should contain slug LIKE, got %s", condition)
	}
	if !strings.Contains(condition, "json_extract(title_json, '$.\"zh-CN\"') LIKE ?") {
		t.Fatalf("condition should contain title zh-CN LIKE, got %s", condition)
	}
	if !strings.Contains(condition, "json_extract(description_json, '$.\"en-US\"') LIKE ?") {
		t.Fatalf("condition should contain description en-US LIKE, got %s", condition)
	}
}

func TestBuildLocalizedLikeConditionByDialectPostgres(t *testing.T) {
	condition, argCount := BuildLocalizedLikeConditionByDialect("postgres", []string{"slug"}, []string{"title_json"})
	if argCount != 4 {
		t.Fatalf("arg count want 4 got %d", argCount)
	}
	if !strings.Contains(condition, "slug ILIKE ?") {
		t.Fatalf("condition should contain slug ILIKE, got %s", condition)
	}
	if !strings.Contains(condition, "(title_json::jsonb ->> 'zh-CN') ILIKE ?") {
		t.Fatalf("condition should contain postgres zh-CN ILIKE, got %s", condition)
	}
}

func TestRepeatLikeArgs(t *testing.T) {
	args := RepeatLikeArgs("%test%", 3)
	if len(args) != 3 {
		t.Fatalf("args len want 3 got %d", len(args))
	}
	for idx, arg := range args {
		if arg != "%test%" {
			t.Fatalf("args[%d] want %%test%% got %v", idx, arg)
		}
	}
}

type boolDefaultProbe struct {
	ID               uint `gorm:"primarykey"`
	AllowNewPurchase bool `gorm:"not null;default:true"`
	AllowRenew       bool `gorm:"not null;default:true"`
}

func TestCreatePreservingFalseBools(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&boolDefaultProbe{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	raw := &boolDefaultProbe{AllowNewPurchase: false, AllowRenew: true}
	if err := db.Create(raw).Error; err != nil {
		t.Fatalf("raw create: %v", err)
	}
	var rawLoaded boolDefaultProbe
	if err := db.First(&rawLoaded, raw.ID).Error; err != nil {
		t.Fatalf("load raw: %v", err)
	}
	if !rawLoaded.AllowNewPurchase {
		t.Fatalf("expected raw gorm.Create to exhibit default:true zero-value overwrite, got false")
	}

	preserved := &boolDefaultProbe{AllowNewPurchase: false, AllowRenew: true}
	if err := CreatePreservingFalseBools(db, preserved, map[string]*bool{
		"allow_new_purchase": &preserved.AllowNewPurchase,
		"allow_renew":        &preserved.AllowRenew,
	}); err != nil {
		t.Fatalf("CreatePreservingFalseBools: %v", err)
	}
	if preserved.AllowNewPurchase || !preserved.AllowRenew {
		t.Fatalf("expected in-memory bools preserved (false, true), got (%v, %v)", preserved.AllowNewPurchase, preserved.AllowRenew)
	}

	var loaded boolDefaultProbe
	if err := db.First(&loaded, preserved.ID).Error; err != nil {
		t.Fatalf("load preserved: %v", err)
	}
	if loaded.AllowNewPurchase || !loaded.AllowRenew {
		t.Fatalf("expected persisted bools (false, true), got (%v, %v)", loaded.AllowNewPurchase, loaded.AllowRenew)
	}
}

// legacyBoolDefaultTrueBaseline 记录存量非指针 bool + gorm:"default:true" 字段棘轮基线。
// 严禁新增；每次消除存量字段时同步从基线删除以收紧约束。
var legacyBoolDefaultTrueBaseline = map[string]struct{}{
	"internal/modules/catalog/category/domain/category.go:Category.IsActive":           {},
	"internal/modules/catalog/mapping/domain/mapping.go:Mapping.IsActive":              {},
	"internal/modules/catalog/mapping/domain/mapping.go:SKUMapping.UpstreamIsActive":   {},
	"internal/modules/catalog/product/domain/sku.go:ProductSKU.IsActive":               {},
	"internal/modules/content/domain/banner.go:Banner.IsActive":                        {},
	"internal/modules/content/domain/post_category.go:PostCategory.IsActive":           {},
	"internal/modules/coupon/domain/coupon.go:Coupon.IsActive":                         {},
	"internal/modules/memberlevel/domain/level.go:MemberLevel.IsActive":                {},
	"internal/modules/payment/domain/channel.go:PaymentChannel.IsActive":               {},
	"internal/modules/promotion/domain/promotion.go:Promotion.IsActive":                {},
	"internal/modules/reseller/domain/order.go:OrderSnapshot.ProfitEligible":           {},
	"internal/modules/reseller/domain/product_setting.go:ProductSetting.IsListed":      {},
	"internal/modules/siteconnection/domain/connection.go:Connection.AllowNewPurchase": {},
	"internal/modules/siteconnection/domain/connection.go:Connection.AllowRenew":       {},
	"internal/modules/staticip/domain/instance.go:RenewPlan.IsActive":                  {},
}

func TestDomainSKUIDFieldsDeclareExplicitColumn(t *testing.T) {
	repoRoot := findRepoRoot(t)
	violations, err := inspectDomainSKUIDColumns(repoRoot, filepath.Join(repoRoot, "internal", "modules"))
	if err != nil {
		t.Fatalf("inspect domain SKUID columns: %v", err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func TestDomainBoolDefaultTrueRatchet(t *testing.T) {
	repoRoot := findRepoRoot(t)
	found, err := inspectDomainBoolDefaultTrue(repoRoot, filepath.Join(repoRoot, "internal", "modules"))
	if err != nil {
		t.Fatalf("inspect domain bool default:true: %v", err)
	}
	for _, key := range found {
		if _, allowed := legacyBoolDefaultTrueBaseline[key]; !allowed {
			t.Errorf(
				"%s uses non-pointer bool with gorm default:true; GORM silently overwrites explicit false on Create — remove default:true and set defaults in constructor, use *bool, or persist via gormutil.CreatePreservingFalseBools",
				key,
			)
		}
	}
}

func TestDomainSKUIDGuardCatchesP3HistoricalMistake(t *testing.T) {
	src := `package domain

type Instance struct {
	LocalSKUID uint ` + "`gorm:\"index;not null\" json:\"local_sku_id\"`" + `
}
`
	violations, err := inspectSourceSKUIDColumns("internal/modules/staticip/domain/instance.go", src)
	if err != nil {
		t.Fatalf("inspect synthetic source: %v", err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0], "column:local_sku_id") {
		t.Fatalf("expected guard to catch P3 LocalSKUID missing column tag and suggest column:local_sku_id, got: %v", violations)
	}
}

func TestDomainBoolDefaultTrueGuardCatchesP2AndP3HistoricalMistake(t *testing.T) {
	src := `package domain

type NewFeature struct {
	AllowNewPurchase bool ` + "`gorm:\"not null;default:true\" json:\"allow_new_purchase\"`" + `
}
`
	keys, err := inspectSourceBoolDefaultTrue("internal/modules/newfeature/domain/feature.go", src)
	if err != nil {
		t.Fatalf("inspect synthetic source: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("expected 1 bool default:true finding, got %v", keys)
	}
	if _, allowed := legacyBoolDefaultTrueBaseline[keys[0]]; allowed {
		t.Fatalf("unexpectedly found synthetic field %s in legacy baseline", keys[0])
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve caller filename")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", "..", ".."))
}

func inspectDomainSKUIDColumns(repoRoot, modulesRoot string) ([]string, error) {
	var violations []string
	err := walkDomainGoFiles(repoRoot, modulesRoot, func(relPath string, file *ast.File, fset *token.FileSet) {
		violations = append(violations, collectSKUIDViolations(relPath, file, fset)...)
	})
	sort.Strings(violations)
	return violations, err
}

func inspectSourceSKUIDColumns(relPath, src string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return collectSKUIDViolations(relPath, file, fset), nil
}

func collectSKUIDViolations(relPath string, file *ast.File, fset *token.FileSet) []string {
	var violations []string
	for _, decl := range file.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.TYPE {
			continue
		}
		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok || structType.Fields == nil {
				continue
			}
			for _, field := range structType.Fields.List {
				if field.Tag == nil {
					continue
				}
				gormTag, ok := extractGormTag(field.Tag.Value)
				if !ok || gormTag == "-" {
					continue
				}
				for _, name := range field.Names {
					if !strings.HasSuffix(name.Name, "SKUID") {
						continue
					}
					if hasExplicitSKUIDColumn(gormTag) {
						continue
					}
					suggested := suggestSKUIDColumnName(name.Name)
					line := fset.Position(field.Pos()).Line
					violations = append(violations, fmt.Sprintf(
						"%s:%d %s.%s omits explicit GORM column tag (GORM maps *SKUID to *skuid); add column:%s to gorm tag",
						relPath, line, typeSpec.Name.Name, name.Name, suggested,
					))
				}
			}
		}
	}
	return violations
}

func inspectDomainBoolDefaultTrue(repoRoot, modulesRoot string) ([]string, error) {
	var found []string
	err := walkDomainGoFiles(repoRoot, modulesRoot, func(relPath string, file *ast.File, _ *token.FileSet) {
		found = append(found, collectBoolDefaultTrue(relPath, file)...)
	})
	sort.Strings(found)
	return found, err
}

func inspectSourceBoolDefaultTrue(relPath, src string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return collectBoolDefaultTrue(relPath, file), nil
}

func collectBoolDefaultTrue(relPath string, file *ast.File) []string {
	var found []string
	for _, decl := range file.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.TYPE {
			continue
		}
		for _, spec := range genDecl.Specs {
			typeSpec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			structType, ok := typeSpec.Type.(*ast.StructType)
			if !ok || structType.Fields == nil {
				continue
			}
			for _, field := range structType.Fields.List {
				if field.Tag == nil {
					continue
				}
				ident, ok := field.Type.(*ast.Ident)
				if !ok || ident.Name != "bool" {
					continue
				}
				gormTag, ok := extractGormTag(field.Tag.Value)
				if !ok || gormTag == "-" {
					continue
				}
				if !hasGormDefaultTrue(gormTag) {
					continue
				}
				for _, name := range field.Names {
					found = append(found, fmt.Sprintf("%s:%s.%s", relPath, typeSpec.Name.Name, name.Name))
				}
			}
		}
	}
	return found
}

func walkDomainGoFiles(repoRoot, modulesRoot string, visit func(relPath string, file *ast.File, fset *token.FileSet)) error {
	return filepath.WalkDir(modulesRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		slashPath := filepath.ToSlash(path)
		if !strings.Contains(slashPath, "/domain/") || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		visit(filepath.ToSlash(rel), parsed, fset)
		return nil
	})
}

func extractGormTag(rawLiteral string) (string, bool) {
	unquoted, err := strconv.Unquote(rawLiteral)
	if err != nil {
		return "", false
	}
	return reflect.StructTag(unquoted).Lookup("gorm")
}

func hasExplicitSKUIDColumn(gormTag string) bool {
	for _, part := range strings.Split(gormTag, ";") {
		trimmed := strings.TrimSpace(part)
		if strings.HasPrefix(trimmed, "column:") {
			col := strings.TrimSpace(strings.TrimPrefix(trimmed, "column:"))
			return strings.HasSuffix(col, "sku_id")
		}
	}
	return false
}

func suggestSKUIDColumnName(fieldName string) string {
	prefix := strings.TrimSuffix(fieldName, "SKUID")
	if prefix == "" {
		return "sku_id"
	}
	var out strings.Builder
	for i, r := range prefix {
		if i > 0 && r >= 'A' && r <= 'Z' {
			out.WriteByte('_')
		}
		out.WriteRune(r)
	}
	return strings.ToLower(out.String()) + "_sku_id"
}

func hasGormDefaultTrue(gormTag string) bool {
	for _, part := range strings.Split(gormTag, ";") {
		normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(part), " ", ""))
		if normalized == "default:true" {
			return true
		}
	}
	return false
}

type structKey struct {
	pkgPath string
	name    string
}

type fkParentRef struct {
	childModel string
	fieldName  string
}

type parsedModelFile struct {
	pkgPath string
	relPath string
	file    *ast.File
	imports map[string]string
}

// legacyStoreJoinsWithoutSoftDeleteBaseline 记录存量 gormstore 中未过滤软删表的 JOIN 棘轮基线。
// 严禁新增；每次消除存量 JOIN 漏过滤时同步调低或删除对应条目。
var legacyStoreJoinsWithoutSoftDeleteBaseline = map[string]int{
	"internal/modules/apicredential/infrastructure/gormstore/store.go:users":                    1,
	"internal/modules/cardsecret/infrastructure/gormstore/store.go:card_secret_batches":         1,
	"internal/modules/dashboard/infrastructure/gormstore/channel.go:payment_channels":           1,
	"internal/modules/giftcard/infrastructure/gormstore/store.go:gift_card_batches":             1,
	"internal/modules/identity/user/infrastructure/gormstore/store.go:wallet_accounts":          1,
	"internal/modules/payment/infrastructure/gormstore/payment_store.go:wallet_recharge_orders": 1,
	"internal/modules/reseller/infrastructure/gormstore/domain.go:reseller_profiles":            2,
	"internal/modules/reseller/infrastructure/gormstore/domain.go:users":                        1,
	"internal/modules/reseller/infrastructure/gormstore/product_setting.go:products":            1,
	"internal/modules/reseller/infrastructure/gormstore/product_setting.go:reseller_profiles":   1,
	"internal/modules/reseller/infrastructure/gormstore/product_setting.go:users":               1,
	"internal/modules/reseller/infrastructure/gormstore/profile.go:users":                       1,
	"internal/modules/reseller/infrastructure/gormstore/site_config.go:reseller_profiles":       1,
	"internal/modules/reseller/infrastructure/gormstore/site_config.go:users":                   1,
	"internal/modules/wallet/infrastructure/gormstore/store.go:users":                           1,
}

var sqlJoinClausePattern = regexp.MustCompile(`(?i)\b(LEFT(?:\s+OUTER)?|RIGHT(?:\s+OUTER)?|INNER)?\s*JOIN\s+([a-zA-Z_][a-zA-Z0-9_]*)(?:\s+(?:AS\s+)?([a-zA-Z_][a-zA-Z0-9_]*))?\s+ON\b`)

func TestEnableSQLiteForeignKeys(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := EnableSQLiteForeignKeys(db); err != nil {
		t.Fatalf("EnableSQLiteForeignKeys: %v", err)
	}
	var fk int
	if err := db.Raw("PRAGMA foreign_keys").Scan(&fk).Error; err != nil || fk != 1 {
		t.Fatalf("expected PRAGMA foreign_keys=1, got %d err=%v", fk, err)
	}
}

func TestNoForUpdateOnFKReferencedParentTables(t *testing.T) {
	repoRoot := findRepoRoot(t)
	tableByStruct, fkParents, _, err := discoverModelMetadata(repoRoot)
	if err != nil {
		t.Fatalf("discover model metadata: %v", err)
	}
	for _, mustExist := range []string{"orders", "users", "products", "site_connections", "affiliate_profiles", "affiliate_withdraw_requests"} {
		if len(fkParents[mustExist]) == 0 {
			t.Fatalf("expected FK parent discovery to include table %q, discovered: %v", mustExist, sortedMapKeys(fkParents))
		}
	}

	violations, err := inspectStoreForUpdateOnFKParents(repoRoot, tableByStruct, fkParents)
	if err != nil {
		t.Fatalf("inspect store FOR UPDATE locks: %v", err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func TestForUpdateGuardCatchesHistoricalDeadlockMistakes(t *testing.T) {
	repoRoot := findRepoRoot(t)
	tableByStruct, fkParents, _, err := discoverModelMetadata(repoRoot)
	if err != nil {
		t.Fatalf("discover model metadata: %v", err)
	}

	orderStoreBefore618fefd := `package gormstore

import (
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct{ db *gorm.DB }

func (r *Store) GetByIDForUpdate(id uint) (*orderdomain.Order, error) {
	var order orderdomain.Order
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("orders.deleted_at IS NULL").First(&order, id).Error
	return &order, err
}
`
	violations, err := inspectSourceForUpdateOnFKParents(
		"internal/modules/order/infrastructure/gormstore/order_store.go",
		"github.com/dujiao-next/internal/modules/order/infrastructure/gormstore",
		orderStoreBefore618fefd,
		tableByStruct,
		fkParents,
	)
	if err != nil {
		t.Fatalf("inspect order_store sample: %v", err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0], `"orders"`) || !strings.Contains(violations[0], "NO KEY UPDATE") {
		t.Fatalf("expected guard to catch orders FOR UPDATE deadlock risk, got: %v", violations)
	}

	repriceStoreSample := `package gormstore

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct{ db *gorm.DB }

func (s *Store) LockConnection(connectionID uint) error {
	var id uint
	return s.db.Table("site_connections").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", connectionID).Take(&id).Error
}
`
	violations, err = inspectSourceForUpdateOnFKParents(
		"internal/modules/staticipsupply/infrastructure/gormstore/reprice_store.go",
		"github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore",
		repriceStoreSample,
		tableByStruct,
		fkParents,
	)
	if err != nil {
		t.Fatalf("inspect reprice_store sample: %v", err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0], `"site_connections"`) {
		t.Fatalf("expected guard to catch site_connections FOR UPDATE deadlock risk, got: %v", violations)
	}

	splitBuilderSample := `package gormstore

import (
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Store struct{ db *gorm.DB }

func (r *Store) LoadSplit(id uint) (*orderdomain.Order, error) {
	query := r.db.Clauses(clause.Locking{Strength: "UPDATE"})
	var order orderdomain.Order
	err := query.First(&order, id).Error
	return &order, err
}
`
	violations, err = inspectSourceForUpdateOnFKParents(
		"internal/modules/order/infrastructure/gormstore/order_store.go",
		"github.com/dujiao-next/internal/modules/order/infrastructure/gormstore",
		splitBuilderSample,
		tableByStruct,
		fkParents,
	)
	if err != nil {
		t.Fatalf("inspect split builder sample: %v", err)
	}
	if len(violations) != 1 || !strings.Contains(violations[0], `"orders"`) {
		t.Fatalf("expected guard to catch multi-statement query builder FOR UPDATE on orders, got: %v", violations)
	}

	cleanSample := `package gormstore

import (
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func (r *Store) GetByIDForUpdate(id uint) (*orderdomain.Order, error) {
	var order orderdomain.Order
	err := r.db.Clauses(gormutil.LockForNoKeyUpdate()).First(&order, id).Error
	return &order, err
}
`
	violations, err = inspectSourceForUpdateOnFKParents(
		"internal/modules/order/infrastructure/gormstore/order_store.go",
		"github.com/dujiao-next/internal/modules/order/infrastructure/gormstore",
		cleanSample,
		tableByStruct,
		fkParents,
	)
	if err != nil {
		t.Fatalf("inspect clean sample: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected clean sample to pass, got: %v", violations)
	}
}

func TestStoreJoinsSoftDeleteRatchet(t *testing.T) {
	repoRoot := findRepoRoot(t)
	_, _, softDeleteTables, err := discoverModelMetadata(repoRoot)
	if err != nil {
		t.Fatalf("discover model metadata: %v", err)
	}
	for _, mustExist := range []string{"users", "orders", "affiliate_profiles", "product_skus", "site_connections"} {
		if !softDeleteTables[mustExist] {
			t.Fatalf("expected soft-delete discovery to include table %q", mustExist)
		}
	}

	findings, err := inspectStoreJoinsSoftDelete(repoRoot, softDeleteTables)
	if err != nil {
		t.Fatalf("inspect store joins: %v", err)
	}
	countByKey := make(map[string]int)
	detailsByKey := make(map[string][]string)
	for _, f := range findings {
		countByKey[f.ratchetKey]++
		detailsByKey[f.ratchetKey] = append(detailsByKey[f.ratchetKey], f.detail)
	}

	keys := sortedMapKeys(countByKey)
	for _, key := range keys {
		allowed := legacyStoreJoinsWithoutSoftDeleteBaseline[key]
		if countByKey[key] > allowed {
			t.Errorf(
				"%s has %d JOIN(s) against soft-deletable table without deleted_at IS NULL filter (baseline %d); add AND <alias>.deleted_at IS NULL in the JOIN ON clause:\n  %s",
				key, countByKey[key], allowed, strings.Join(detailsByKey[key], "\n  "),
			)
		}
	}
}

func TestStoreJoinsSoftDeleteGuardCatchesHistoricalMistake(t *testing.T) {
	repoRoot := findRepoRoot(t)
	_, _, softDeleteTables, err := discoverModelMetadata(repoRoot)
	if err != nil {
		t.Fatalf("discover model metadata: %v", err)
	}

	missingLeftJoinFilter := `package gormstore

import "gorm.io/gorm"

func listProfiles(db *gorm.DB, like string) *gorm.DB {
	return db.Joins("LEFT JOIN users ON users.id = affiliate_profiles.user_id").
		Where("users.email LIKE ?", like)
}
`
	findings, err := inspectSourceJoinsSoftDelete("internal/modules/affiliate/infrastructure/gormstore/store.go", missingLeftJoinFilter, softDeleteTables)
	if err != nil {
		t.Fatalf("inspect missing left join sample: %v", err)
	}
	if len(findings) != 1 || findings[0].table != "users" {
		t.Fatalf("expected 1 soft-delete JOIN finding on users, got: %+v", findings)
	}

	cleanLeftJoin := `package gormstore

import "gorm.io/gorm"

func listProfiles(db *gorm.DB, like string) *gorm.DB {
	return db.Joins("LEFT JOIN users ON users.id = affiliate_profiles.user_id AND users.deleted_at IS NULL").
		Where("users.email LIKE ?", like)
}
`
	findings, err = inspectSourceJoinsSoftDelete("internal/modules/affiliate/infrastructure/gormstore/store.go", cleanLeftJoin, softDeleteTables)
	if err != nil {
		t.Fatalf("inspect clean left join sample: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected clean left join to pass, got: %+v", findings)
	}
}

func discoverModelMetadata(repoRoot string) (map[structKey]string, map[string][]fkParentRef, map[string]bool, error) {
	const modulePrefix = "github.com/dujiao-next/"
	roots := []string{
		filepath.Join(repoRoot, "internal", "modules"),
		filepath.Join(repoRoot, "internal", "bootstrap", "database", "migrations"),
	}

	var parsedFiles []parsedModelFile
	explicitTables := make(map[structKey]string)
	structFields := make(map[structKey]map[string]struct{})
	allStructs := make(map[structKey]struct{})
	hasDeletedAt := make(map[structKey]bool)

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			slash := filepath.ToSlash(path)
			if !strings.Contains(slash, "/domain/") &&
				!strings.Contains(slash, "/gormstore/") &&
				!strings.Contains(slash, "/migrations/") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return fmt.Errorf("parse %s: %w", path, err)
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			pkgDir := filepath.ToSlash(filepath.Dir(relSlash))
			pkgPath := modulePrefix + pkgDir

			parsedFiles = append(parsedFiles, parsedModelFile{
				pkgPath: pkgPath,
				relPath: relSlash,
				file:    file,
				imports: collectImportMap(file),
			})

			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					if d.Tok != token.TYPE {
						continue
					}
					for _, spec := range d.Specs {
						ts, ok := spec.(*ast.TypeSpec)
						if !ok {
							continue
						}
						st, ok := ts.Type.(*ast.StructType)
						if !ok || st.Fields == nil {
							continue
						}
						key := structKey{pkgPath: pkgPath, name: ts.Name.Name}
						allStructs[key] = struct{}{}
						fields := make(map[string]struct{})
						for _, f := range st.Fields.List {
							for _, n := range f.Names {
								fields[n.Name] = struct{}{}
								if n.Name == "DeletedAt" {
									hasDeletedAt[key] = true
								}
							}
						}
						structFields[key] = fields
					}
				case *ast.FuncDecl:
					if d.Recv == nil || len(d.Recv.List) == 0 || d.Name.Name != "TableName" || d.Body == nil {
						continue
					}
					recvName := receiverTypeName(d.Recv.List[0].Type)
					if recvName == "" {
						continue
					}
					if table := extractReturnedStringLiteral(d.Body); table != "" {
						explicitTables[structKey{pkgPath: pkgPath, name: recvName}] = table
					}
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, nil, err
		}
	}

	tableByStruct := make(map[structKey]string, len(allStructs))
	softDeleteTables := make(map[string]bool)
	for key := range allStructs {
		tableName := defaultGormTableName(key.name)
		if explicit, ok := explicitTables[key]; ok {
			tableName = explicit
		}
		tableByStruct[key] = tableName
		if hasDeletedAt[key] && strings.Contains(key.pkgPath, "/domain") {
			softDeleteTables[tableName] = true
		}
	}

	fkParents := make(map[string][]fkParentRef)
	for _, pf := range parsedFiles {
		for _, decl := range pf.file.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || st.Fields == nil {
					continue
				}
				ownerKey := structKey{pkgPath: pf.pkgPath, name: ts.Name.Name}
				ownerTable := tableByStruct[ownerKey]
				ownerFields := structFields[ownerKey]

				for _, field := range st.Fields.List {
					if field.Tag == nil {
						continue
					}
					gormTag, ok := extractGormTag(field.Tag.Value)
					if !ok || gormTag == "-" {
						continue
					}
					fkField := extractGormTagOption(gormTag, "foreignKey")
					if fkField == "" {
						continue
					}
					fieldName := ""
					if len(field.Names) > 0 {
						fieldName = field.Names[0].Name
					}
					if _, isSlice := field.Type.(*ast.ArrayType); isSlice {
						addFKParentRef(fkParents, ownerTable, fmt.Sprintf("%s.%s", ts.Name.Name, fieldName), fkField)
						continue
					}
					targetKey, ok := resolveStructTypeExpr(field.Type, pf.pkgPath, pf.imports)
					if !ok {
						continue
					}
					targetTable := tableByStruct[targetKey]
					if targetTable == "" {
						targetTable = defaultGormTableName(targetKey.name)
					}
					if _, ownerHasFK := ownerFields[fkField]; ownerHasFK {
						addFKParentRef(fkParents, targetTable, ts.Name.Name, fieldName)
					} else {
						addFKParentRef(fkParents, ownerTable, fmt.Sprintf("%s.%s", ts.Name.Name, fieldName), fkField)
					}
				}
			}
		}
	}

	return tableByStruct, fkParents, softDeleteTables, nil
}

func addFKParentRef(m map[string][]fkParentRef, parentTable, childModel, fieldName string) {
	if parentTable == "" {
		return
	}
	for _, existing := range m[parentTable] {
		if existing.childModel == childModel && existing.fieldName == fieldName {
			return
		}
	}
	m[parentTable] = append(m[parentTable], fkParentRef{childModel: childModel, fieldName: fieldName})
}

func inspectStoreForUpdateOnFKParents(
	repoRoot string,
	tableByStruct map[structKey]string,
	fkParents map[string][]fkParentRef,
) ([]string, error) {
	const modulePrefix = "github.com/dujiao-next/"
	var violations []string
	modulesRoot := filepath.Join(repoRoot, "internal", "modules")

	err := filepath.WalkDir(modulesRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		slash := filepath.ToSlash(path)
		if !strings.Contains(slash, "/gormstore/") || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		pkgPath := modulePrefix + filepath.ToSlash(filepath.Dir(relSlash))
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		violations = append(violations, collectForUpdateViolations(relSlash, pkgPath, file, fset, tableByStruct, fkParents)...)
		return nil
	})
	sort.Strings(violations)
	return violations, err
}

func inspectSourceForUpdateOnFKParents(
	relPath, pkgPath, src string,
	tableByStruct map[structKey]string,
	fkParents map[string][]fkParentRef,
) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return collectForUpdateViolations(relPath, pkgPath, file, fset, tableByStruct, fkParents), nil
}

func collectForUpdateViolations(
	relPath, pkgPath string,
	file *ast.File,
	fset *token.FileSet,
	tableByStruct map[structKey]string,
	fkParents map[string][]fkParentRef,
) []string {
	imports := collectImportMap(file)
	var violations []string

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		varTypes := collectFuncVarTypes(fn, pkgPath, imports)
		inspectBlockForUpdate(relPath, pkgPath, imports, fn.Body, fset, varTypes, tableByStruct, fkParents, &violations)
	}
	return violations
}

func inspectBlockForUpdate(
	relPath, pkgPath string,
	imports map[string]string,
	body *ast.BlockStmt,
	fset *token.FileSet,
	varTypes map[string]structKey,
	tableByStruct map[structKey]string,
	fkParents map[string][]fkParentRef,
	violations *[]string,
) {
	if body == nil {
		return
	}
	var walkBlock func(block *ast.BlockStmt)
	walkBlock = func(block *ast.BlockStmt) {
		if block == nil {
			return
		}
		for i, stmt := range block.List {
			inspectStmtForUpdate(relPath, pkgPath, imports, stmt, block.List[i+1:], fset, varTypes, tableByStruct, fkParents, violations, walkBlock)
		}
	}
	walkBlock(body)
}

func inspectStmtForUpdate(
	relPath, pkgPath string,
	imports map[string]string,
	stmt ast.Stmt,
	following []ast.Stmt,
	fset *token.FileSet,
	varTypes map[string]structKey,
	tableByStruct map[structKey]string,
	fkParents map[string][]fkParentRef,
	violations *[]string,
	walkBlock func(*ast.BlockStmt),
) {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		walkBlock(s)
		return
	case *ast.IfStmt:
		if s.Init != nil {
			inspectStmtForUpdate(relPath, pkgPath, imports, s.Init, nil, fset, varTypes, tableByStruct, fkParents, violations, walkBlock)
		}
		walkBlock(s.Body)
		if s.Else != nil {
			inspectStmtForUpdate(relPath, pkgPath, imports, s.Else, nil, fset, varTypes, tableByStruct, fkParents, violations, walkBlock)
		}
		return
	case *ast.ForStmt:
		walkBlock(s.Body)
		return
	case *ast.RangeStmt:
		walkBlock(s.Body)
		return
	case *ast.SwitchStmt:
		walkBlock(s.Body)
		return
	case *ast.CaseClause:
		for i, sub := range s.Body {
			inspectStmtForUpdate(relPath, pkgPath, imports, sub, s.Body[i+1:], fset, varTypes, tableByStruct, fkParents, violations, walkBlock)
		}
		return
	}

	var lockLine int
	ast.Inspect(stmt, func(inner ast.Node) bool {
		if fnLit, ok := inner.(*ast.FuncLit); ok {
			walkBlock(fnLit.Body)
			return false
		}
		if lockLine == 0 && isForUpdateLockingLiteral(inner) {
			lockLine = fset.Position(inner.Pos()).Line
		}
		return true
	})
	if lockLine == 0 {
		return
	}

	lockedTable := resolveLockedTableInNode(stmt, pkgPath, imports, varTypes, tableByStruct)
	if lockedTable == "" {
		if queryVar := assignedVarName(stmt); queryVar != "" {
			for _, next := range following {
				if usesIdent(next, queryVar) {
					if tbl := resolveLockedTableInNode(next, pkgPath, imports, varTypes, tableByStruct); tbl != "" {
						lockedTable = tbl
						break
					}
				}
			}
		}
	}
	if lockedTable == "" {
		return
	}
	refs := fkParents[lockedTable]
	if len(refs) == 0 {
		return
	}
	childList := make([]string, 0, len(refs))
	for _, r := range refs {
		childList = append(childList, r.childModel)
	}
	sort.Strings(childList)
	*violations = append(*violations, fmt.Sprintf(
		"%s:%d locks FK-referenced parent table %q (referenced by %s) with clause.Locking{Strength: \"UPDATE\"}; in PostgreSQL this deadlocks with child FOR KEY SHARE locks — use gormutil.LockForNoKeyUpdate() (clause.Locking{Strength: \"NO KEY UPDATE\"})",
		relPath, lockLine, lockedTable, strings.Join(childList, ", "),
	))
}

func assignedVarName(stmt ast.Stmt) string {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) == 0 {
		return ""
	}
	if ident, ok := assign.Lhs[0].(*ast.Ident); ok && ident.Name != "_" {
		return ident.Name
	}
	return ""
}

func usesIdent(node ast.Node, name string) bool {
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		if ident, ok := n.(*ast.Ident); ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

func isForUpdateLockingLiteral(node ast.Node) bool {
	comp, ok := node.(*ast.CompositeLit)
	if !ok {
		return false
	}
	sel, ok := comp.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Locking" {
		return false
	}
	for _, elt := range comp.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Strength" {
			continue
		}
		lit, ok := kv.Value.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		val, err := strconv.Unquote(lit.Value)
		if err == nil && strings.EqualFold(strings.TrimSpace(val), "UPDATE") {
			return true
		}
	}
	return false
}

func resolveLockedTableInNode(
	node ast.Node,
	pkgPath string,
	imports map[string]string,
	varTypes map[string]structKey,
	tableByStruct map[structKey]string,
) string {
	var tableFromTableCall string
	var tableFromModelOrDest string

	ast.Inspect(node, func(n ast.Node) bool {
		if _, isFnLit := n.(*ast.FuncLit); isFnLit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		switch sel.Sel.Name {
		case "Table":
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if raw, err := strconv.Unquote(lit.Value); err == nil {
					tableFromTableCall = normalizeSQLTableIdentifier(raw)
				}
			}
		case "Model", "First", "Take", "Last", "Find":
			if tableFromModelOrDest == "" {
				if key, ok := resolveArgStructKey(call.Args[0], pkgPath, imports, varTypes); ok {
					if tbl, found := tableByStruct[key]; found {
						tableFromModelOrDest = tbl
					} else {
						tableFromModelOrDest = defaultGormTableName(key.name)
					}
				}
			}
		}
		return true
	})
	if tableFromTableCall != "" {
		return tableFromTableCall
	}
	return tableFromModelOrDest
}

type storeJoinFinding struct {
	ratchetKey string
	table      string
	detail     string
}

func inspectStoreJoinsSoftDelete(repoRoot string, softDeleteTables map[string]bool) ([]storeJoinFinding, error) {
	var findings []storeJoinFinding
	modulesRoot := filepath.Join(repoRoot, "internal", "modules")

	err := filepath.WalkDir(modulesRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		slash := filepath.ToSlash(path)
		if !strings.Contains(slash, "/gormstore/") || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		findings = append(findings, collectStoreJoinFindings(filepath.ToSlash(rel), file, fset, softDeleteTables)...)
		return nil
	})
	return findings, err
}

func inspectSourceJoinsSoftDelete(relPath, src string, softDeleteTables map[string]bool) ([]storeJoinFinding, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return collectStoreJoinFindings(relPath, file, fset, softDeleteTables), nil
}

func collectStoreJoinFindings(relPath string, file *ast.File, fset *token.FileSet, softDeleteTables map[string]bool) []storeJoinFinding {
	var findings []storeJoinFinding

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		fnSQLStrings := strings.ToLower(collectStringLiterals(fn.Body))

		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Joins" {
				return true
			}
			joinSQL, ok := extractStaticStringExpr(call.Args[0])
			if !ok || strings.TrimSpace(joinSQL) == "" {
				return true
			}
			matches := sqlJoinClausePattern.FindAllStringSubmatch(joinSQL, -1)
			if len(matches) == 0 {
				return true
			}
			lowerJoinSQL := strings.ToLower(joinSQL)
			line := fset.Position(call.Pos()).Line
			for _, m := range matches {
				kind := strings.ToUpper(strings.TrimSpace(m[1]))
				table := strings.ToLower(strings.TrimSpace(m[2]))
				alias := strings.ToLower(strings.TrimSpace(m[3]))
				if !softDeleteTables[table] {
					continue
				}
				target := alias
				if target == "" {
					target = table
				}
				if hasDeletedAtNullCheck(lowerJoinSQL, target, table) {
					continue
				}
				// INNER JOIN / plain JOIN can equivalently filter deleted_at IS NULL in WHERE.
				// LEFT/RIGHT JOIN must filter in the JOIN ON clause so NULL non-matches stay intact.
				if !strings.HasPrefix(kind, "LEFT") && !strings.HasPrefix(kind, "RIGHT") && hasDeletedAtNullCheck(fnSQLStrings, target, table) {
					continue
				}
				findings = append(findings, storeJoinFinding{
					ratchetKey: fmt.Sprintf("%s:%s", relPath, table),
					table:      table,
					detail:     fmt.Sprintf("%s:%d Joins(%q) omits %s.deleted_at IS NULL", relPath, line, joinSQL, target),
				})
			}
			return true
		})
	}
	return findings
}

func hasDeletedAtNullCheck(lowerSQL, alias, table string) bool {
	for _, prefix := range []string{alias, table} {
		if prefix == "" {
			continue
		}
		needle := prefix + ".deleted_at"
		idx := 0
		for {
			pos := strings.Index(lowerSQL[idx:], needle)
			if pos < 0 {
				break
			}
			rest := strings.TrimSpace(lowerSQL[idx+pos+len(needle):])
			if strings.HasPrefix(rest, "is null") {
				return true
			}
			idx += pos + len(needle)
		}
	}
	return false
}

func extractStaticStringExpr(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		if err != nil {
			return "", false
		}
		return v, true
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, okL := extractStaticStringExpr(e.X)
		right, okR := extractStaticStringExpr(e.Y)
		if okL && okR {
			return left + right, true
		}
		if okL {
			return left, true
		}
		if okR {
			return right, true
		}
	}
	return "", false
}

func collectStringLiterals(node ast.Node) string {
	var parts []string
	ast.Inspect(node, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if v, err := strconv.Unquote(lit.Value); err == nil {
			parts = append(parts, v)
		}
		return true
	})
	return strings.Join(parts, " ")
}

func resolveArgStructKey(expr ast.Expr, pkgPath string, imports map[string]string, varTypes map[string]structKey) (structKey, bool) {
	if unary, ok := expr.(*ast.UnaryExpr); ok && unary.Op == token.AND {
		expr = unary.X
	}
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return resolveStructTypeExpr(e.Type, pkgPath, imports)
	case *ast.Ident:
		key, ok := varTypes[e.Name]
		return key, ok
	}
	return structKey{}, false
}

func collectFuncVarTypes(fn *ast.FuncDecl, pkgPath string, imports map[string]string) map[string]structKey {
	out := make(map[string]structKey)
	if fn.Type != nil && fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			if key, ok := resolveStructTypeExpr(field.Type, pkgPath, imports); ok {
				for _, n := range field.Names {
					out[n.Name] = key
				}
			}
		}
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.ValueSpec:
			if n.Type != nil {
				if key, ok := resolveStructTypeExpr(n.Type, pkgPath, imports); ok {
					for _, name := range n.Names {
						out[name.Name] = key
					}
				}
			}
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				return true
			}
			for i := 0; i < len(n.Lhs) && i < len(n.Rhs); i++ {
				ident, ok := n.Lhs[i].(*ast.Ident)
				if !ok {
					continue
				}
				if key, ok := resolveArgStructKey(n.Rhs[i], pkgPath, imports, out); ok {
					out[ident.Name] = key
				}
			}
		}
		return true
	})
	return out
}

func resolveStructTypeExpr(expr ast.Expr, pkgPath string, imports map[string]string) (structKey, bool) {
	for {
		switch e := expr.(type) {
		case *ast.StarExpr:
			expr = e.X
		case *ast.ArrayType:
			expr = e.Elt
		default:
			goto done
		}
	}
done:
	switch e := expr.(type) {
	case *ast.Ident:
		if isGoBuiltinType(e.Name) {
			return structKey{}, false
		}
		return structKey{pkgPath: pkgPath, name: e.Name}, true
	case *ast.SelectorExpr:
		pkgIdent, ok := e.X.(*ast.Ident)
		if !ok {
			return structKey{}, false
		}
		impPath, ok := imports[pkgIdent.Name]
		if !ok {
			return structKey{}, false
		}
		return structKey{pkgPath: impPath, name: e.Sel.Name}, true
	}
	return structKey{}, false
}

func collectImportMap(file *ast.File) map[string]string {
	out := make(map[string]string)
	for _, imp := range file.Imports {
		pathVal, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(pathVal)
		if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
			alias = imp.Name.Name
		}
		out[alias] = pathVal
	}
	return out
}

func receiverTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func extractReturnedStringLiteral(body *ast.BlockStmt) string {
	for _, stmt := range body.List {
		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		lit, ok := ret.Results[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		val, err := strconv.Unquote(lit.Value)
		if err == nil {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func extractGormTagOption(gormTag, key string) string {
	prefix := strings.ToLower(key) + ":"
	for _, part := range strings.Split(gormTag, ";") {
		trimmed := strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(trimmed), prefix) {
			return strings.TrimSpace(trimmed[len(prefix):])
		}
	}
	return ""
}

func normalizeSQLTableIdentifier(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	name := strings.Trim(fields[0], "`\"'")
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	return strings.ToLower(name)
}

func defaultGormTableName(structName string) string {
	snake := toSnakeCase(structName)
	switch {
	case strings.HasSuffix(snake, "y") && len(snake) > 1 && !strings.ContainsRune("aeiou", rune(snake[len(snake)-2])):
		return snake[:len(snake)-1] + "ies"
	case strings.HasSuffix(snake, "s"), strings.HasSuffix(snake, "x"), strings.HasSuffix(snake, "ch"), strings.HasSuffix(snake, "sh"):
		return snake + "es"
	default:
		return snake + "s"
	}
}

func toSnakeCase(s string) string {
	var out strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
				if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') || (prev >= 'A' && prev <= 'Z' && nextLower) {
					out.WriteByte('_')
				}
			}
			out.WriteRune(r + ('a' - 'A'))
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func isGoBuiltinType(name string) bool {
	switch name {
	case "bool", "byte", "complex64", "complex128", "error", "float32", "float64",
		"int", "int8", "int16", "int32", "int64", "rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "any":
		return true
	}
	return false
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
