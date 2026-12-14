## Summary

<!-- Briefly describe what this PR changes and why. -->

## Related Issue

<!-- Closes #... -->

## Verification Checklist

- [ ] `go vet ./...` passes
- [ ] `go test ./... -count=1` passes (new tests added for behavior/security changes)
- [ ] `golangci-lint` reports zero new issues
- [ ] Frontend builds cleanly (`cd frontend && npm run build`) if UI files were modified
- [ ] No real tokens, private keys, `.env` secrets, or personal paths included
