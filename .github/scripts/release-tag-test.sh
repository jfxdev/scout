#!/usr/bin/env bash
# Exercises release-tag.sh against a throwaway repository. "date" and "gh" are
# replaced, so no real release is read or written.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/release-tag.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid
export FAKE_RELEASES="$tmp/releases" FAKE_NOW="$tmp/now"
REAL_DATE="$(command -v date)"
export REAL_DATE

mkdir "$tmp/bin" "$FAKE_RELEASES"
# The fixed instant still goes through the real "date", so TZ is really applied.
cat >"$tmp/bin/date" <<'EOF'
#!/usr/bin/env bash
now="$(cat "$FAKE_NOW")"
if "$REAL_DATE" --version >/dev/null 2>&1; then
  exec "$REAL_DATE" -d "@$now" "$@"
fi
exec "$REAL_DATE" -r "$now" "$@"
EOF
cat >"$tmp/bin/gh" <<'EOF'
#!/usr/bin/env bash
# gh release view <tag> --json isDraft --jq .isDraft
[ -z "${FAKE_GH_DOWN:-}" ] || { echo "HTTP 502" >&2; exit 1; }
[ -f "$FAKE_RELEASES/$3" ] || { echo "release not found" >&2; exit 1; }
cat "$FAKE_RELEASES/$3"
EOF
chmod +x "$tmp/bin/date" "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH"

git init -q --bare "$tmp/origin.git"
git clone -q "$tmp/origin.git" "$tmp/work" 2>/dev/null
cd "$tmp/work"

new_commit() {
  git commit -q --allow-empty -m "$1"
  git push -q origin HEAD:refs/heads/main
  git rev-parse HEAD
}
publish() { echo false >"$FAKE_RELEASES/$1"; }
# Instants are UTC; São Paulo is three hours behind.
at() {
  if "$REAL_DATE" --version >/dev/null 2>&1; then
    "$REAL_DATE" -u -d "$1" +%s >"$FAKE_NOW"
  else
    "$REAL_DATE" -u -j -f '%Y-%m-%d %H:%M:%S' "$1" +%s >"$FAKE_NOW"
  fi
}

failures=0
# check <name> <commit> <expected output, empty for "nothing to publish">
check() {
  local got
  : >"$tmp/output"
  if ! GITHUB_SHA="$2" GITHUB_OUTPUT="$tmp/output" "$script" >"$tmp/log" 2>&1; then
    got="error"
  else
    got="$(paste -sd' ' - <"$tmp/output")"
  fi
  if [ "$got" = "$3" ]; then
    echo "ok   $1: ${got:-no-op}"
  else
    echo "FAIL $1: expected '$3', got '$got'"
    cat "$tmp/log"
    failures=$((failures + 1))
  fi
}
tagged() { git ls-remote origin "refs/tags/$1" | cut -f1; }
expect_tag_on() {
  [ "$(tagged "$2")" = "$3" ] && { echo "ok   $1"; return; }
  echo "FAIL $1: $2 is on '$(tagged "$2")', expected $3"
  failures=$((failures + 1))
}

legacy="$(new_commit legacy)"
git push -q origin "$legacy:refs/tags/v0.1.0"

at '2026-12-17 12:00:00'
first="$(new_commit first)"
check "first of the day" "$first" "tag=v2026.12.17 latest=true"
expect_tag_on "tag reserved on origin" v2026.12.17 "$first"
check "rerun resumes a reserved tag without release" "$first" "tag=v2026.12.17 latest=true"
publish v2026.12.17
check "rerun of a released commit" "$first" ""

second="$(new_commit second)"
check "second of the day" "$second" "tag=v2026.12.17.1 latest=true"
publish v2026.12.17.1

# The third run dies before its release; a fourth commit must not take its tag.
third="$(new_commit third)"
check "third of the day" "$third" "tag=v2026.12.17.2 latest=true"
fourth="$(new_commit fourth)"
check "reserved tag of another commit is skipped" "$fourth" "tag=v2026.12.17.3 latest=true"
publish v2026.12.17.3
check "recovery behind a newer release" "$third" "tag=v2026.12.17.2 latest=false"
expect_tag_on "recovery moves no tag" v2026.12.17.2 "$third"

# 02:30 UTC on the 18th is still the 17th in São Paulo.
at '2026-12-18 02:30:00'
late="$(new_commit late)"
check "before midnight in São Paulo" "$late" "tag=v2026.12.17.4 latest=true"

at '2026-12-18 03:00:00'
check "rerun after midnight keeps the tag" "$late" "tag=v2026.12.17.4 latest=true"
next="$(new_commit next)"
check "first after midnight in São Paulo" "$next" "tag=v2026.12.18 latest=true"

# Gaps and two-digit suffixes: 9 and 10 sort as numbers, annotated tags count.
git push -q origin "$legacy:refs/tags/v2026.12.18.9"
git tag -a -m annotated v2026.12.18.10 "$legacy"
git push -q origin v2026.12.18.10
git tag -d v2026.12.18.10 >/dev/null
eleventh="$(new_commit eleventh)"
check "next after the highest suffix" "$eleventh" "tag=v2026.12.18.11 latest=true"

annotated="$(new_commit annotated)"
git tag -a -m annotated v2026.12.18.12 "$annotated"
git push -q origin v2026.12.18.12
git tag -d v2026.12.18.12 >/dev/null
check "annotated tag is matched to its commit" "$annotated" "tag=v2026.12.18.12 latest=true"

# The name is taken between listing and pushing: the push loses, then retries.
racer="$(new_commit racer)"
cat >"$tmp/origin.git/hooks/pre-receive" <<EOF
#!/bin/sh
[ -f "$tmp/raced" ] && exit 0
touch "$tmp/raced"
env -u GIT_QUARANTINE_PATH git update-ref refs/tags/v2026.12.18.13 $legacy
exit 1
EOF
chmod +x "$tmp/origin.git/hooks/pre-receive"
check "lost race takes the following number" "$racer" "tag=v2026.12.18.14 latest=true"
expect_tag_on "winner of the race keeps its tag" v2026.12.18.13 "$legacy"
rm "$tmp/origin.git/hooks/pre-receive"

FAKE_GH_DOWN=1 check "release lookup failure stops the job" "$first" "error"
echo true >"$FAKE_RELEASES/v2026.12.18.14"
check "draft release stops the job" "$racer" "error"

expect_tag_on "legacy tag untouched" v0.1.0 "$legacy"

[ "$failures" -eq 0 ] || { echo "$failures check(s) failed."; exit 1; }
