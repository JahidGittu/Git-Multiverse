# GitMultiverse CLI Latency Benchmarks (`v2.5.2`)

Measured on Windows 11 (`amd64`, Go 1.26) via `TestP1_5_WhoamiAndStatusWarmLatency` (`internal/cmd/cli_contract_test.go`) against a compiled `gitm.exe` subprocess:

| Command | Before (`v2.5.1` subprocess chain) | After (`v2.5.2` pure-Go `FastReadRepoIdentity`) | Speedup |
| :-- | --: | --: | --: |
| `gitm whoami` (cold) | `738.9 ms` | **`94.3 ms`** | **7.8x faster** |
| `gitm whoami` (warm) | `661.0 ms` | **`37.6 ms`** | **17.6x faster** |
| `gitm status` (warm) | `492.8 ms` | **`80.9 ms`** | **6.1x faster** |

## Why It Changed
- `v2.5.1` spawned 6–12 sequential `git` subprocesses and called `InitializeDB` + `.jwt_secret` creation on every `whoami` and `status` call.
- `v2.5.2` reads `.git/config`, `config.worktree`, `GIT_CONFIG_GLOBAL` (`~/.gitconfig`), and matching `includeIf` profile `.gitconfig` files directly in Go (`internal/services/fast_identity.go`) with zero `git` subprocess spawns and zero disk writes on read-only commands.

## How to Re-run
```bash
go test -v -run TestP1_5_WhoamiAndStatusWarmLatency ./internal/cmd/...
```
