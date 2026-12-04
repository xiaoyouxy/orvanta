#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
UPDATE_SCRIPT="${SCRIPT_DIR}/update-changelog.sh"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

TEST_CHANGELOG="${TMP_DIR}/CHANGELOG.md"

bash -n "$UPDATE_SCRIPT"

CHANGELOG_FILE="$TEST_CHANGELOG" "$UPDATE_SCRIPT" --rebuild
grep -q '^## \[Unreleased\]$' "$TEST_CHANGELOG"
grep -q '^## \[v1\.6\.2\] - 2026-12-03$' "$TEST_CHANGELOG"
grep -q '^## \[v1\.6\.1\] - 2026-12-01$' "$TEST_CHANGELOG"
grep -q '^## \[v1\.6\.0\] - 2026-12-01$' "$TEST_CHANGELOG"
grep -q '新增返利佣金不可变快照' "$TEST_CHANGELOG"
if grep -q '移除 GoReleaser 发布工作流' "$TEST_CHANGELOG"; then
  echo "expected chore commit to be excluded" >&2
  exit 1
fi

cp "$TEST_CHANGELOG" "${TMP_DIR}/before_unreleased.md"
CHANGELOG_FILE="$TEST_CHANGELOG" "$UPDATE_SCRIPT"
diff -u "${TMP_DIR}/before_unreleased.md" "$TEST_CHANGELOG"

CHANGELOG_FILE="$TEST_CHANGELOG" RELEASE_DATE="2026-12-04" "$UPDATE_SCRIPT" v1.7.0
grep -q '^## \[v1\.7\.0\] - 2026-12-04$' "$TEST_CHANGELOG"
grep -q '暂无未发布变更' "$TEST_CHANGELOG"

cp "$TEST_CHANGELOG" "${TMP_DIR}/after_v170.md"
CHANGELOG_FILE="$TEST_CHANGELOG" RELEASE_DATE="2026-12-04" "$UPDATE_SCRIPT" v1.7.0
diff -u "${TMP_DIR}/after_v170.md" "$TEST_CHANGELOG"

if CHANGELOG_FILE="$TEST_CHANGELOG" "$UPDATE_SCRIPT" bad-version >/dev/null 2>&1; then
  echo "expected invalid version to fail" >&2
  exit 1
fi

echo "PASS: update-changelog_test.sh"
