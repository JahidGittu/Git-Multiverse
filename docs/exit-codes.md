# GitMultiverse CLI Exit Codes

`gitm` uses a predictable exit-code contract for scripts, hooks, and CI pipelines:

| Exit Code | Meaning | Output Contract |
| :--: | :-- | :-- |
| `0` | Success | Command output on `stdout`, no usage text. Bare `gitm` without a TTY prints help and exits `0`. |
| `1` | Runtime error | Exactly one `Error: ...` line on `stderr`, no usage spam. Examples: missing repo, network error, missing `--yes` in non-interactive mode, `doctor` failure. |
| `2` | Usage error | `Error: ...` line plus command usage once on `stderr`. Examples: unknown subcommand (`gitm env typo`), unknown flag, invalid arguments. |
| `3` | Blocked by safety guard | `Error: ...` line on `stderr` naming the explicit override flag. Examples: staged `.env`/secret blocked (`--allow-secrets`), conflict markers blocked (`--allow-conflict-markers`), rewriting signed commits blocked (`--strip-signatures` / `--resign`). |
