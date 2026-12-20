# GitMultiverse Identity Check Action

Validate that all commits in a pull request use authorized email addresses and domains. Enforce corporate identity policies in CI.

## Usage

```yaml
name: Identity Check
on: [pull_request]

jobs:
  check-identity:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - uses: JahidGittu/Git-Multiverse/action@main
        with:
          allowed-domains: 'company.com,corp.net'
          require-signing: 'true'
          block-noreply: 'true'
```

## Inputs

| Input | Description | Required | Default |
|-------|-------------|----------|---------|
| `allowed-emails` | Comma-separated allowed email addresses | No | (any) |
| `allowed-domains` | Comma-separated allowed email domains | No | (any) |
| `require-signing` | Require GPG-signed commits | No | `false` |
| `block-noreply` | Block GitHub noreply emails | No | `false` |
| `base-ref` | Base ref to compare against | No | auto |

## Outputs

| Output | Description |
|--------|-------------|
| `violations` | Number of violations found |
| `details` | JSON array of violation details |

## Examples

### Allow only corporate emails

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-domains: 'company.com'
```

### Require signed commits from specific emails

```yaml
- uses: JahidGittu/Git-Multiverse/action@main
  with:
    allowed-emails: 'dev@company.com,ci@company.com'
    require-signing: 'true'
```

---

See the main [GitMultiverse repository](https://github.com/JahidGittu/Git-Multiverse) and [Bangla Video Walkthrough](https://github.com/JahidGittu/Git-Multiverse#video-walkthrough-bangla) for full multi-account Git workflow & `.env` vault documentation.
