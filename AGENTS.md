# AGENTS.md — filelength

Small Go CLI (`cmd/filelength`), no dependencies. Shared by every repo that wants a file-size ratchet; keep behaviour changes backwards compatible and the baseline format stable (`{limit, note, files}`).

- Branch from `origin/main`, open a PR, squash-merge; Conventional Commits titles.
- `go vet ./... && go test -race ./...` before pushing; the CI job also runs the tool on itself.
- A release is a `v*` tag; `release.yml` builds the binaries and `checksums.txt`.
- A new language is an entry in `syntaxByExt` (`cmd/filelength/count.go`) plus a test in `filelength_test.go`.
