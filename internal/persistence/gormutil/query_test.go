package gormutil

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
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
