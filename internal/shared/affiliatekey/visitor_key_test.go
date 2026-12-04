package affiliatekey

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestTelegramVisitorKey(t *testing.T) {
	if got := TelegramVisitorKey("", "9001"); got != "channel:tg:9001" {
		t.Fatalf("got %q, want channel:tg:9001", got)
	}
	if got := TelegramVisitorKey("  custom-vk  ", "9001"); got != "custom-vk" {
		t.Fatalf("got %q, want custom-vk", got)
	}
	if got := TelegramVisitorKey("", "  "); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestPublicVisitorKeyIsolation(t *testing.T) {
	for _, reserved := range []string{"channel:tg:9001", " CHANNEL:TG:9001 ", "Channel:foo"} {
		if !IsReservedChannelVisitorKey(reserved) {
			t.Fatalf("expected %q to be reserved", reserved)
		}
		if got := SanitizePublicVisitorKey(reserved); got != "" {
			t.Fatalf("SanitizePublicVisitorKey(%q) = %q, want empty", reserved, got)
		}
	}
	if IsReservedChannelVisitorKey("vk-web-123") {
		t.Fatalf("expected web visitor key not to be reserved")
	}
	if got := SanitizePublicVisitorKey("  vk-web-123  "); got != "vk-web-123" {
		t.Fatalf("SanitizePublicVisitorKey = %q, want vk-web-123", got)
	}
}

func TestNoHardcodedChannelVisitorKeyPrefixesInModules(t *testing.T) {
	repoRoot := findRepoRoot(t)
	violations, err := inspectModuleVisitorKeyLiterals(repoRoot, filepath.Join(repoRoot, "internal", "modules"))
	if err != nil {
		t.Fatalf("inspect module visitor key literals: %v", err)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func TestChannelVisitorKeyGuardCatchesHistoricalHardcodedPrefixes(t *testing.T) {
	samples := []struct {
		path string
		src  string
	}{
		{
			path: "internal/modules/channelapi/transport/http/channel_identity.go",
			src: `package channelhttp

func channelAffiliateVisitorKey(rawVisitorKey, channelUserID string) string {
	return "channel:tg:" + channelUserID
}
`,
		},
		{
			path: "internal/modules/affiliate/transport/http/handler.go",
			src: `package http

import "strings"

func isReserved(v string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "channel:")
}
`,
		},
	}

	for _, tc := range samples {
		violations, err := inspectSourceVisitorKeyLiterals(tc.path, tc.src)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.path, err)
		}
		if len(violations) != 1 || !strings.Contains(violations[0], "internal/shared/affiliatekey") {
			t.Fatalf("expected guard to catch %s and suggest internal/shared/affiliatekey, got: %v", tc.path, violations)
		}
	}

	clean := `package channelhttp

import "github.com/dujiao-next/internal/shared/affiliatekey"

func channelAffiliateVisitorKey(rawVisitorKey, channelUserID string) string {
	return affiliatekey.TelegramVisitorKey(rawVisitorKey, channelUserID)
}
`
	violations, err := inspectSourceVisitorKeyLiterals("internal/modules/channelapi/transport/http/channel_identity.go", clean)
	if err != nil {
		t.Fatalf("parse clean sample: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("expected clean sample to pass, got: %v", violations)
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

func inspectModuleVisitorKeyLiterals(repoRoot, modulesRoot string) ([]string, error) {
	var violations []string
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
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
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
		violations = append(violations, collectVisitorKeyLiteralViolations(filepath.ToSlash(rel), parsed, fset)...)
		return nil
	})
	sort.Strings(violations)
	return violations, err
}

func inspectSourceVisitorKeyLiterals(relPath, src string) ([]string, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	return collectVisitorKeyLiteralViolations(relPath, parsed, fset), nil
}

func collectVisitorKeyLiteralViolations(relPath string, file *ast.File, fset *token.FileSet) []string {
	var violations []string
	ast.Inspect(file, func(node ast.Node) bool {
		lit, ok := node.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		val, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		lower := strings.ToLower(strings.TrimSpace(val))
		if lower == ChannelNamespacePrefix || strings.HasPrefix(lower, TelegramChannelPrefix) {
			line := fset.Position(lit.Pos()).Line
			violations = append(violations, fmt.Sprintf(
				"%s:%d hardcodes channel visitor key prefix %q; use internal/shared/affiliatekey (TelegramVisitorKey / IsReservedChannelVisitorKey / SanitizePublicVisitorKey) instead",
				relPath, line, val,
			))
		}
		return true
	})
	return violations
}
