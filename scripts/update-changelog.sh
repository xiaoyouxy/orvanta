#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(git rev-parse --show-toplevel)"
CHANGELOG_FILE="${CHANGELOG_FILE:-${REPO_ROOT}/CHANGELOG.md}"
CLEANUP_FILES=()

cleanup() {
  local f
  for f in "${CLEANUP_FILES[@]+"${CLEANUP_FILES[@]}"}"; do
    rm -f "$f"
  done
}
trap cleanup EXIT

usage() {
  cat <<'EOF'
Usage:
  scripts/update-changelog.sh                 Update [Unreleased] from latest v* tag to HEAD
  scripts/update-changelog.sh <version>       Create or replace [<version>] - YYYY-MM-DD from latest v* tag to HEAD
  scripts/update-changelog.sh --rebuild       Rebuild entire CHANGELOG.md from all v* tags plus [Unreleased]

Environment:
  CHANGELOG_FILE   Override output path (default: <repo>/CHANGELOG.md)
  RELEASE_DATE     Override YYYY-MM-DD date when writing a version section
EOF
}

emit_range_body() {
  local range="$1"
  git -C "$REPO_ROOT" log --no-merges --reverse --format='%h%x09%s' "$range" | awk -F'\t' '
    function push(group, text, hash) {
      count[group]++
      items[group, count[group]] = "- " text " (`" hash "`)"
    }
    {
      hash = $1
      subj = $2
      if (subj ~ /^(test|chore|ci|build)(\([^)]*\))?:/ || subj ~ /^Merge (pull request|branch)/ || subj ~ /^docs(\([^)]*\))?: 更新 .*变更日志/) {
        next
      }
      if (subj ~ /^feat(\([^)]*\))?:/) {
        sub(/^feat(\([^)]*\))?:[[:space:]]*/, "", subj)
        push("feat", subj, hash)
      } else if (subj ~ /^fix(\([^)]*\))?:/) {
        sub(/^fix(\([^)]*\))?:[[:space:]]*/, "", subj)
        push("fix", subj, hash)
      } else if (subj ~ /^perf(\([^)]*\))?:/) {
        sub(/^perf(\([^)]*\))?:[[:space:]]*/, "", subj)
        push("perf", subj, hash)
      } else if (subj ~ /^refactor(\([^)]*\))?:/) {
        sub(/^refactor(\([^)]*\))?:[[:space:]]*/, "", subj)
        push("refactor", subj, hash)
      } else if (subj ~ /^docs(\([^)]*\))?:/) {
        sub(/^docs(\([^)]*\))?:[[:space:]]*/, "", subj)
        push("docs", subj, hash)
      } else {
        push("other", subj, hash)
      }
    }
    END {
      order[1] = "feat";     title["feat"] = "新增功能"
      order[2] = "fix";      title["fix"] = "问题修复"
      order[3] = "perf";     title["perf"] = "性能优化"
      order[4] = "refactor"; title["refactor"] = "重构优化"
      order[5] = "docs";     title["docs"] = "文档变更"
      order[6] = "other";    title["other"] = "其他变更"

      printed = 0
      for (i = 1; i <= 6; i++) {
        g = order[i]
        if (count[g] > 0) {
          if (printed) {
            printf "\n"
          }
          printf "### %s\n\n", title[g]
          for (j = 1; j <= count[g]; j++) {
            printf "%s\n", items[g, j]
          }
          printed = 1
        }
      }
    }
  '
}

header_block() {
  cat <<'EOF'
# 更新日志

本文件按版本记录仓库面向用户与运维的变更，使用 `scripts/update-changelog.sh` 基于 Conventional Commits 自动生成，发版打 tag 前提交随代码归档。
EOF
}

latest_tag_excluding() {
  local exclude="${1:-}"
  local tag
  while IFS= read -r tag; do
    [[ -z "$tag" ]] && continue
    if [[ -n "$exclude" && "$tag" == "$exclude" ]]; then
      continue
    fi
    printf '%s\n' "$tag"
    return 0
  done < <(git -C "$REPO_ROOT" tag -l 'v*' --sort=-version:refname)
}

rebuild_all() {
  local tmp_file
  tmp_file="$(mktemp)"
  CLEANUP_FILES+=("$tmp_file")

  header_block > "$tmp_file"

  local tags=()
  local tag
  while IFS= read -r tag; do
    [[ -n "$tag" ]] && tags+=("$tag")
  done < <(git -C "$REPO_ROOT" tag -l 'v*' --sort=-version:refname)

  local unreleased_range="HEAD"
  if [[ "${#tags[@]}" -gt 0 ]]; then
    unreleased_range="${tags[0]}..HEAD"
  fi
  local unreleased_body
  unreleased_body="$(emit_range_body "$unreleased_range")"
  {
    printf '\n## [Unreleased]\n'
    if [[ -n "$unreleased_body" ]]; then
      printf '\n%s\n' "$unreleased_body"
    else
      printf '\n- 暂无未发布变更\n'
    fi
  } >> "$tmp_file"

  local i prev range tag_date body
  for ((i = 0; i < ${#tags[@]}; i++)); do
    tag="${tags[$i]}"
    if (( i + 1 < ${#tags[@]} )); then
      prev="${tags[$((i + 1))]}"
      range="${prev}..${tag}"
    else
      range="$tag"
    fi
    tag_date="$(git -C "$REPO_ROOT" log -1 --format='%cs' "$tag")"
    body="$(emit_range_body "$range")"
    {
      printf '\n## [%s] - %s\n' "$tag" "$tag_date"
      if [[ -n "$body" ]]; then
        printf '\n%s\n' "$body"
      else
        printf '\n- 维护性发布\n'
      fi
    } >> "$tmp_file"
  done

  mv "$tmp_file" "$CHANGELOG_FILE"
}

upsert_section() {
  local target_version="$1"
  local release_date="$2"
  local new_body="$3"

  if [[ ! -f "$CHANGELOG_FILE" ]]; then
    rebuild_all
  fi

  local tmp_section tmp_out
  tmp_section="$(mktemp)"
  tmp_out="$(mktemp)"
  CLEANUP_FILES+=("$tmp_section" "$tmp_out")

  if [[ "$target_version" == "Unreleased" ]]; then
    {
      printf '## [Unreleased]\n'
      if [[ -n "$new_body" ]]; then
        printf '\n%s\n' "$new_body"
      else
        printf '\n- 暂无未发布变更\n'
      fi
    } > "$tmp_section"

    awk -v secfile="$tmp_section" '
      BEGIN {
        while ((getline line < secfile) > 0) {
          section = section line "\n"
        }
        close(secfile)
        in_unreleased = 0
        inserted = 0
      }
      /^## \[Unreleased\]/ {
        printf "%s", section
        in_unreleased = 1
        inserted = 1
        next
      }
      /^## \[/ {
        if (in_unreleased) {
          in_unreleased = 0
          printf "\n"
        } else if (!inserted) {
          printf "%s\n", section
          inserted = 1
        }
      }
      !in_unreleased { print }
      END {
        if (!inserted) {
          printf "\n%s", section
        }
      }
    ' "$CHANGELOG_FILE" > "$tmp_out"
  else
    {
      printf '## [Unreleased]\n\n- 暂无未发布变更\n\n## [%s] - %s\n' "$target_version" "$release_date"
      if [[ -n "$new_body" ]]; then
        printf '\n%s\n' "$new_body"
      else
        printf '\n- 维护性发布\n'
      fi
    } > "$tmp_section"

    awk -v secfile="$tmp_section" -v ver="$target_version" '
      BEGIN {
        while ((getline line < secfile) > 0) {
          section = section line "\n"
        }
        close(secfile)
        target_prefix = "## [" ver "]"
        skip = 0
        inserted = 0
      }
      /^## \[Unreleased\]/ {
        if (!inserted) {
          printf "%s", section
          inserted = 1
        }
        skip = 1
        next
      }
      index($0, target_prefix) == 1 {
        if (!inserted) {
          printf "%s", section
          inserted = 1
        }
        skip = 1
        next
      }
      /^## \[/ {
        if (skip) {
          skip = 0
          printf "\n"
        } else if (!inserted) {
          printf "%s\n", section
          inserted = 1
        }
      }
      !skip { print }
      END {
        if (!inserted) {
          printf "\n%s", section
        }
      }
    ' "$CHANGELOG_FILE" > "$tmp_out"
  fi

  mv "$tmp_out" "$CHANGELOG_FILE"
}

main() {
  local arg="${1:-}"
  case "$arg" in
    -h|--help)
      usage
      exit 0
      ;;
    --rebuild)
      rebuild_all
      exit 0
      ;;
    "")
      local prev_tag range body
      prev_tag="$(latest_tag_excluding "")"
      range="HEAD"
      if [[ -n "$prev_tag" ]]; then
        range="${prev_tag}..HEAD"
      fi
      body="$(emit_range_body "$range")"
      upsert_section "Unreleased" "" "$body"
      ;;
    *)
      if [[ ! "$arg" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]; then
        printf 'invalid version tag: %s (expected format like v1.7.0)\n' "$arg" >&2
        exit 1
      fi
      local prev_tag range body rel_date
      prev_tag="$(latest_tag_excluding "$arg")"
      range="HEAD"
      if [[ -n "$prev_tag" ]]; then
        range="${prev_tag}..HEAD"
      fi
      rel_date="${RELEASE_DATE:-$(date +%Y-%m-%d)}"
      body="$(emit_range_body "$range")"
      upsert_section "$arg" "$rel_date" "$body"
      ;;
  esac
}

main "$@"
