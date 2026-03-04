#!/usr/bin/env bash
# Rewrite all commits to show only Jahid Hossen as author/committer.
# WARNING: Destructive! Back up your repo first. Run from repo root.
#
# Usage: ./scripts/rewrite-authors.sh
# Then:   git push --force origin main

set -e

AUTHOR_NAME="Jahid Hossen"
AUTHOR_EMAIL="jahid.hossen.me@gmail.com"

echo "=== Git Author Rewrite ==="
echo "This will rewrite ALL commits to: $AUTHOR_NAME <$AUTHOR_EMAIL>"
echo ""
echo "WARNING: This will:"
echo "  - Change all commit hashes"
echo "  - Require 'git push --force' (overwrites remote)"
echo "  - Break anyone else's clone (they must re-clone)"
echo "  - May require re-tagging releases"
echo ""
read -p "Continue? (yes/no): " confirm
[[ "$confirm" != "yes" ]] && echo "Aborted." && exit 1

git filter-branch -f --env-filter "
export GIT_AUTHOR_NAME=\"$AUTHOR_NAME\"
export GIT_AUTHOR_EMAIL=\"$AUTHOR_EMAIL\"
export GIT_COMMITTER_NAME=\"$AUTHOR_NAME\"
export GIT_COMMITTER_EMAIL=\"$AUTHOR_EMAIL\"
" --tag-name-filter cat -- --all

echo ""
echo "Done. Now run: git push --force origin main"
echo "For all branches: git push --force origin --all"
