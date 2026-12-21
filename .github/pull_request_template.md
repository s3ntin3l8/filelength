## Summary

<!-- What changed, why, and any context. -->

### Changes made

<!-- Numbered list of changes per file or component. -->

### Key design decisions

<!-- Rationale for non-obvious choices. -->

## Test plan / Verification

- [ ] `make check` (lint, test, build, golangci-lint)
- [ ] `make vulncheck`
- [ ] A new language or counting rule has a test in `cmd/filelength/filelength_test.go`
- [ ] Docs updated (`README.md`, `AGENTS.md`) if behaviour, flags or the baseline format changed

Closes #<!-- Issue number -->

<!--
PR title must use a Conventional Commits prefix (feat:, fix:, chore:, docs:, ...).
This repo squash-merges PRs and Release Please parses the PR title, not the
individual commits -- an unprefixed title silently drops from the changelog.
-->
