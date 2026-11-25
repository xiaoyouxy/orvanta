package i18n

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var fmtVerbPattern = regexp.MustCompile(`%(?:%|[-+# 0]*(?:\d+|\*)?(?:\.(?:\d+|\*))?[vTtbcdoOqxXUeEfFgGsp])`)

func TestMessagesThreeLocaleParityAndPlaceholders(t *testing.T) {
	violations := validateMessageBundles(messages, []string{LocaleZH, LocaleTW, LocaleEN})
	for _, v := range violations {
		t.Error(v)
	}
}

func TestMessagesParityGuardCatchesMissingKeyAndVerbDrift(t *testing.T) {
	broken := map[string]map[string]string{
		LocaleZH: {
			"error.demo_ok":    "等待 %d 秒",
			"error.demo_extra": "仅简体存在",
		},
		LocaleTW: {
			"error.demo_ok": "等待 %s 秒",
		},
		LocaleEN: {
			"error.demo_ok":    "Wait %d seconds",
			"error.demo_extra": "   ",
		},
	}

	violations := validateMessageBundles(broken, []string{LocaleZH, LocaleTW, LocaleEN})
	joined := strings.Join(violations, "\n")
	if !strings.Contains(joined, "error.demo_extra") {
		t.Fatalf("expected missing/empty key violation for error.demo_extra, got:\n%s", joined)
	}
	if !strings.Contains(joined, "placeholder mismatch") || !strings.Contains(joined, "error.demo_ok") {
		t.Fatalf("expected fmt placeholder mismatch violation for error.demo_ok, got:\n%s", joined)
	}
}

func validateMessageBundles(bundles map[string]map[string]string, requiredLocales []string) []string {
	var violations []string
	unionKeys := make(map[string]struct{})
	for _, locale := range requiredLocales {
		bundle, ok := bundles[locale]
		if !ok {
			violations = append(violations, fmt.Sprintf("internal/i18n/messages.go missing required locale bundle %q", locale))
			continue
		}
		for key := range bundle {
			unionKeys[key] = struct{}{}
		}
	}

	sortedKeys := make([]string, 0, len(unionKeys))
	for key := range unionKeys {
		sortedKeys = append(sortedKeys, key)
	}
	sort.Strings(sortedKeys)

	baseLocale := requiredLocales[0]
	for _, key := range sortedKeys {
		var baseVerbs []string
		hasBase := false
		for _, locale := range requiredLocales {
			bundle := bundles[locale]
			val, exists := bundle[key]
			if !exists {
				violations = append(violations, fmt.Sprintf("internal/i18n/messages.go: key %q missing in locale %q; add translations for zh-CN, zh-TW, and en-US together", key, locale))
				continue
			}
			if strings.TrimSpace(val) == "" {
				violations = append(violations, fmt.Sprintf("internal/i18n/messages.go: key %q has empty translation in locale %q", key, locale))
				continue
			}
			verbs := extractFmtVerbs(val)
			if locale == baseLocale {
				baseVerbs = verbs
				hasBase = true
			} else if hasBase && !equalStringSlices(baseVerbs, verbs) {
				violations = append(violations, fmt.Sprintf("internal/i18n/messages.go: key %q placeholder mismatch between %s (%v) and %s (%v)", key, baseLocale, baseVerbs, locale, verbs))
			}
		}
	}
	return violations
}

func extractFmtVerbs(msg string) []string {
	matches := fmtVerbPattern.FindAllString(msg, -1)
	verbs := make([]string, 0, len(matches))
	for _, m := range matches {
		if m == "%%" {
			continue
		}
		verbs = append(verbs, m)
	}
	sort.Strings(verbs)
	return verbs
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
