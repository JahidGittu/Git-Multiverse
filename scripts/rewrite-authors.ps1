# Rewrite all commits to show only Jahid Hossen as author/committer.
# WARNING: Destructive! Back up your repo first. Run from repo root.
#
# Usage: .\scripts\rewrite-authors.ps1
# Then:   git push --force origin main

$AuthorName = "Jahid Hossen"
$AuthorEmail = "jahid.hossen.me@gmail.com"

Write-Host "=== Git Author Rewrite ===" -ForegroundColor Yellow
Write-Host "This will rewrite ALL commits to: $AuthorName <$AuthorEmail>"
Write-Host ""
Write-Host "WARNING: This will:" -ForegroundColor Red
Write-Host "  - Change all commit hashes"
Write-Host "  - Require 'git push --force' (overwrites remote)"
Write-Host "  - Break anyone else's clone (they must re-clone)"
Write-Host "  - May require re-tagging releases"
Write-Host ""
$confirm = Read-Host "Continue? (yes/no)"
if ($confirm -ne "yes") {
    Write-Host "Aborted."
    exit 1
}

$envFilter = "export GIT_AUTHOR_NAME=`"$AuthorName`"; export GIT_AUTHOR_EMAIL=`"$AuthorEmail`"; export GIT_COMMITTER_NAME=`"$AuthorName`"; export GIT_COMMITTER_EMAIL=`"$AuthorEmail`""
git filter-branch -f --env-filter $envFilter --tag-name-filter cat -- --all

Write-Host ""
Write-Host "Done. Now run: git push --force origin main" -ForegroundColor Green
Write-Host "For all branches: git push --force origin --all"
