#!/usr/bin/env bash
# GitMultiverse - End-to-End CLI Integration Test (macOS / Linux)
# Run from project root:  bash scripts/test-e2e.sh
set -euo pipefail

PASS=0; FAIL=0; TOTAL=0
GITM="./bin/gitm"

test_step() {
  local name="$1"; shift
  TOTAL=$((TOTAL+1))
  printf "[%d] %s ..." "$TOTAL" "$name"
  if "$@" >/dev/null 2>&1; then
    printf " \033[32mPASS\033[0m\n"
    PASS=$((PASS+1))
  else
    printf " \033[31mFAIL\033[0m\n"
    FAIL=$((FAIL+1))
  fi
}

echo ""
echo "=== GitMultiverse End-to-End CLI Tests ==="
echo ""

# Build
if [ "${SKIP_BUILD:-}" != "1" ]; then
  test_step "Build gitm" go build -o bin/gitm ./cmd/gitm
fi

[ -x "$GITM" ] || { echo "ERROR: $GITM not found"; exit 1; }

# Help & version
test_step "gitm --help"    $GITM --help
test_step "gitm --version" $GITM --version

# Account lifecycle
test_step "gitm account add"  $GITM account add --name test-e2e --email "e2e@test.local" --username e2euser --provider github
test_step "gitm account list" $GITM account list

# Status
test_step "gitm status" $GITM status

# Detect
test_step "gitm detect" $GITM detect "https://github.com/user/repo.git"

# Doctor
test_step "gitm doctor" $GITM doctor

# Rules
TMPDIR_RULE="$(mktemp -d)"
test_step "gitm rule add"    $GITM rule add --dir "$TMPDIR_RULE" --account test-e2e
test_step "gitm rule list"   $GITM rule list
test_step "gitm rule remove" $GITM rule remove --dir "$TMPDIR_RULE"
rm -rf "$TMPDIR_RULE"

# Backup / Restore
BACKUP_FILE="$(mktemp)"
test_step "gitm backup"  $GITM backup --output "$BACKUP_FILE"
test_step "gitm restore" $GITM restore --input "$BACKUP_FILE" --force
rm -f "$BACKUP_FILE"

# Prompt
test_step "gitm prompt"              $GITM prompt
test_step "gitm prompt --install bash" $GITM prompt --install bash

# Help-only & new Workbench CLI commands
for cmd in ssh-key scan fix auth init use hook install remove-user rescue whoami repo credential; do
  test_step "gitm $cmd --help" $GITM "$cmd" --help
done

# Cleanup
test_step "gitm account credential --help" $GITM account credential --help
test_step "gitm account delete" $GITM account delete test-e2e --force

# Summary
echo ""
if [ "$FAIL" -eq 0 ]; then
  printf "=== Results: %d/%d passed ===\n" "$PASS" "$TOTAL"
else
  printf "=== Results: %d/%d passed, \033[31m%d failed\033[0m ===\n" "$PASS" "$TOTAL" "$FAIL"
fi
echo ""

exit "$FAIL"
