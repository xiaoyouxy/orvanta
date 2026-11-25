package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplicationTransactionsDoNotCallGORMMethods(t *testing.T) {
	repositoryRoot := findRepositoryRoot(t)
	modulesDirectory := filepath.Join(repositoryRoot, "internal", "modules")
	gormMethods := map[string]struct{}{
		"Model": {}, "Table": {}, "Where": {}, "Create": {}, "Save": {},
		"Updates": {}, "Update": {}, "Delete": {}, "Exec": {}, "Raw": {},
	}

	err := filepath.WalkDir(modulesDirectory, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.Contains(filepath.ToSlash(path), "/application/") ||
			!strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		fileSet := token.NewFileSet()
		parsed, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}

		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			receiver, ok := selector.X.(*ast.Ident)
			if !ok || receiver.Name != "tx" {
				return true
			}
			if _, isGORMMethod := gormMethods[selector.Sel.Name]; !isGORMMethod {
				return true
			}

			position := fileSet.Position(call.Pos())
			relativePath, relErr := filepath.Rel(repositoryRoot, position.Filename)
			if relErr != nil {
				relativePath = position.Filename
			}
			t.Errorf(
				"%s:%d calls tx.%s directly; application transactions must use contract ports instead of GORM methods",
				filepath.ToSlash(relativePath),
				position.Line,
				selector.Sel.Name,
			)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("inspect application transactions: %v", err)
	}
}

func TestGormTransactionClosuresDoNotTouchOuterOrGlobalDB(t *testing.T) {
	repositoryRoot := findRepositoryRoot(t)
	roots := []string{
		filepath.Join(repositoryRoot, "internal", "modules"),
		filepath.Join(repositoryRoot, "internal", "workflows"),
	}

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" || entry.Name() == "integrationtest" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				return nil
			}
			fileSet := token.NewFileSet()
			parsed, err := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repositoryRoot, path)
			if err != nil {
				return err
			}
			for _, violation := range inspectGormTransactionClosures(filepath.ToSlash(rel), parsed, fileSet) {
				t.Error(violation)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("inspect transaction closures under %s: %v", root, err)
		}
	}
}

func TestGormTransactionBoundaryGuardCatchesOuterAndGlobalDB(t *testing.T) {
	src := `package gormstore

import (
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"gorm.io/gorm"
)

type Store struct{ db *gorm.DB }

func (s *Store) BadTx() error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := s.db.Exec("SELECT 1").Error; err != nil {
			return err
		}
		return gormdb.DB.Exec("UPDATE t SET x = 1").Error
	})
}
`
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "internal/modules/demo/infrastructure/gormstore/store.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse synthetic source: %v", err)
	}
	violations := inspectGormTransactionClosures("internal/modules/demo/infrastructure/gormstore/store.go", parsed, fset)
	if len(violations) != 2 {
		t.Fatalf("expected 2 violations (outer s.db and global gormdb.DB), got %d: %v", len(violations), violations)
	}
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "s.db") || !strings.Contains(joined, "gormdb.DB") {
		t.Fatalf("expected violations to name both s.db and gormdb.DB, got:\n%s", joined)
	}
}

func inspectGormTransactionClosures(relPath string, file *ast.File, fset *token.FileSet) []string {
	var violations []string
	for _, decl := range file.Decls {
		funcDecl, ok := decl.(*ast.FuncDecl)
		if !ok || funcDecl.Body == nil {
			continue
		}
		receiverName := ""
		if funcDecl.Recv != nil && len(funcDecl.Recv.List) > 0 && len(funcDecl.Recv.List[0].Names) > 0 {
			receiverName = funcDecl.Recv.List[0].Names[0].Name
		}

		ast.Inspect(funcDecl.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Transaction" {
				return true
			}
			fnLit, ok := call.Args[0].(*ast.FuncLit)
			if !ok || fnLit.Body == nil || !hasGormDBParam(fnLit.Type) {
				return true
			}
			txParamName := gormDBParamName(fnLit.Type)

			ast.Inspect(fnLit.Body, func(inner ast.Node) bool {
				innerSel, ok := inner.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if ident, ok := innerSel.X.(*ast.Ident); ok {
					if ident.Name == "gormdb" && innerSel.Sel.Name == "DB" {
						line := fset.Position(innerSel.Pos()).Line
						violations = append(violations, fmt.Sprintf(
							"%s:%d references global gormdb.DB inside Transaction(func(%s *gorm.DB) error); use %s / WithTx(%s) or pre-read settings before starting the transaction to avoid SQLite MaxOpenConns=1 deadlocks",
							relPath, line, txParamName, txParamName, txParamName,
						))
						return true
					}
					if receiverName != "" && ident.Name == receiverName && innerSel.Sel.Name == "db" {
						line := fset.Position(innerSel.Pos()).Line
						violations = append(violations, fmt.Sprintf(
							"%s:%d accesses outer %s.db inside Transaction(func(%s *gorm.DB) error); use %s / WithTx(%s) instead so all queries stay on the transaction handle",
							relPath, line, receiverName, txParamName, txParamName, txParamName,
						))
						return true
					}
				}
				return true
			})
			return false
		})
	}
	return violations
}

func hasGormDBParam(fnType *ast.FuncType) bool {
	return gormDBParamName(fnType) != ""
}

func gormDBParamName(fnType *ast.FuncType) string {
	if fnType == nil || fnType.Params == nil {
		return ""
	}
	for _, field := range fnType.Params.List {
		star, ok := field.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "gorm" || sel.Sel.Name != "DB" {
			continue
		}
		if len(field.Names) > 0 {
			return field.Names[0].Name
		}
		return "tx"
	}
	return ""
}
