package gormutil

import (
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var localizedJSONSearchKeys = append([]string(nil), constants.SupportedLocales...)

func DialectName(db *gorm.DB) string {
	if db == nil || db.Dialector == nil {
		return "sqlite"
	}
	name := strings.ToLower(strings.TrimSpace(db.Dialector.Name()))
	if name == "" {
		return "sqlite"
	}
	return name
}

func JSONTextExpr(db *gorm.DB, column, key string) string {
	return JSONTextExprByDialect(DialectName(db), column, key)
}

func JSONTextExprByDialect(dialect, column, key string) string {
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "postgres", "postgresql":
		return fmt.Sprintf("(%s::jsonb ->> '%s')", column, key)
	default:
		return fmt.Sprintf("json_extract(%s, '$.\"%s\"')", column, key)
	}
}

func JSONArrayLengthExpr(db *gorm.DB, column string) string {
	return JSONArrayLengthExprByDialect(DialectName(db), column)
}

func JSONArrayLengthExprByDialect(dialect, column string) string {
	switch strings.ToLower(strings.TrimSpace(dialect)) {
	case "postgres", "postgresql":
		return fmt.Sprintf("jsonb_array_length(COALESCE(%s::jsonb, '[]'::jsonb))", column)
	default:
		return fmt.Sprintf("json_array_length(COALESCE(%s, '[]'))", column)
	}
}

// BuildLocalizedLikeCondition 构建普通列和多语言 JSON 列的模糊查询条件。
func BuildLocalizedLikeCondition(db *gorm.DB, plainColumns, jsonColumns []string) (string, int) {
	return BuildLocalizedLikeConditionByDialect(DialectName(db), plainColumns, jsonColumns)
}

func BuildLocalizedLikeConditionByDialect(dialect string, plainColumns, jsonColumns []string) (string, int) {
	parts := make([]string, 0, len(plainColumns)+len(jsonColumns)*len(localizedJSONSearchKeys))
	argCount := 0
	operator := "LIKE"
	if normalized := strings.ToLower(strings.TrimSpace(dialect)); normalized == "postgres" || normalized == "postgresql" {
		operator = "ILIKE"
	}

	for _, column := range plainColumns {
		trimmed := strings.TrimSpace(column)
		if trimmed == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %s ?", trimmed, operator))
		argCount++
	}

	for _, column := range jsonColumns {
		trimmed := strings.TrimSpace(column)
		if trimmed == "" {
			continue
		}
		for _, key := range localizedJSONSearchKeys {
			parts = append(parts, fmt.Sprintf("%s %s ?", JSONTextExprByDialect(dialect, trimmed, key), operator))
			argCount++
		}
	}

	return strings.Join(parts, " OR "), argCount
}

func RepeatLikeArgs(like string, count int) []interface{} {
	args := make([]interface{}, 0, count)
	for i := 0; i < count; i++ {
		args = append(args, like)
	}
	return args
}

func ApplyPagination(query *gorm.DB, page, pageSize int) *gorm.DB {
	if query == nil || pageSize <= 0 {
		return query
	}
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	return query.Limit(pageSize).Offset(offset)
}

// CreatePreservingFalseBools 创建含 default:true 布尔字段的记录，确保显式传入的 false
// 不被 GORM 的零值默认回填静默覆盖为 true，并保持调用方内存结构体同步。
func CreatePreservingFalseBools(db *gorm.DB, record any, boolPtrs map[string]*bool) error {
	falseCols := make(map[string]any)
	falsePtrs := make([]*bool, 0, len(boolPtrs))
	for col, ptr := range boolPtrs {
		if ptr != nil && !*ptr {
			falseCols[col] = false
			falsePtrs = append(falsePtrs, ptr)
		}
	}

	if err := db.Create(record).Error; err != nil {
		return err
	}
	if len(falseCols) == 0 {
		return nil
	}

	if err := db.Model(record).UpdateColumns(falseCols).Error; err != nil {
		return err
	}
	for _, ptr := range falsePtrs {
		*ptr = false
	}
	return nil
}

// LockForNoKeyUpdate 返回 SELECT ... FOR NO KEY UPDATE 行锁。
// PostgreSQL 下可串行更新且不与子表外键隐式申请的 FOR KEY SHARE 死锁；SQLite 下为 no-op。
func LockForNoKeyUpdate() clause.Locking {
	return clause.Locking{Strength: "NO KEY UPDATE"}
}

// EnableSQLiteForeignKeys 在 SQLite 连接上显式开启并校验 PRAGMA foreign_keys = ON，
// 并收敛连接池为单连接以避免新连接回退到 foreign_keys=OFF，确保测试期捕获 PostgreSQL 外键违规。
func EnableSQLiteForeignKeys(db *gorm.DB) error {
	if db == nil || DialectName(db) != "sqlite" {
		return nil
	}
	if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
		return err
	}
	var enabled int
	if err := db.Raw("PRAGMA foreign_keys").Scan(&enabled).Error; err != nil {
		return err
	}
	if enabled != 1 {
		return fmt.Errorf("sqlite PRAGMA foreign_keys did not activate (got %d)", enabled)
	}
	return nil
}
