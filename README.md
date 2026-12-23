# filelength

A per-file code-line ceiling with a **ratchet** baseline, for repos that want to stop monoliths without a big-bang refactor.

- Every file stays at or under the limit (default **1200 code lines**: blank and comment-only lines excluded, tests included).
- Files already over it are recorded in a baseline at their current size and may **only shrink**.
- In CI, `-base <ref>` also refuses a baseline entry that was added or raised relative to the default branch, so the ratchet cannot be loosened by editing the baseline. The comparison is against the fork point (`git merge-base HEAD <ref>`), so a default branch that lowered an entry since you branched is not read as you raising it. `-strict` makes the check fail instead of passing quietly when it cannot run: it needs `-base`, and the base must already have a baseline. Use it for pull requests; leave it off for the PR that first adopts the guard.

Languages: Go (exact, via `go/scanner`), TypeScript/JavaScript, SQL, Java, Kotlin, Swift, Rust, Python. A line with code and a trailing comment counts; every line of a multi-line string counts (a Python docstring or a raw SQL query is code). Files with a `Code generated ... DO NOT EDIT` or `@generated` header, or a comment in their first lines saying "generated" and "do not edit" in any case, `.d.ts`, `.min.js`, and `third_party/`, `vendor/`, `node_modules/` are never measured.

## Use

```sh
filelength -init                  # write the first baseline from the tree, commit it
filelength                        # check (pre-commit hook)
filelength -base origin/main      # check + refuse a raised baseline (CI; needs fetch-depth: 0)
filelength -base origin/main -strict   # ...and fail if that comparison cannot run
filelength -update                # after a split: lower or drop entries that shrank
filelength -version
```

Install a pinned release (static binaries and `checksums.txt` on the [releases page](https://github.com/s3ntin3l8/filelength/releases)) or, with Go:

```sh
go run github.com/s3ntin3l8/filelength/cmd/filelength@v0.1.0
```

### As a pre-commit hook

```yaml
repos:
  - repo: https://github.com/s3ntin3l8/filelength
    rev: v0.2.0   # the first release that ships the hook; later tags work too
    hooks:
      - id: filelength
```

pre-commit builds the tool itself (`language: golang`), so the repo needs no Go setup. The hook checks the working tree; the "baseline entry was raised" comparison needs `-base <ref>` and belongs in CI. The hook manifest exists from v0.2.0 on: pre-commit reads it from the pinned `rev`.

## Config

`.filelength.json` at the repo root is optional; every field has a default.

```json
{
  "limit": 1200,
  "baseline": ".filelength-baseline.json",
  "exclude": ["internal/db/migrations/", "*.pb.go", "docs/contract/*"]
}
```

`limit` only seeds the baseline on `-init`. After that the baseline's own `limit` is authoritative, because `-base` guards it against being raised; a `.filelength.json` limit that disagrees with it is an error. `-base` finds the base ref's baseline through the config *as committed on that ref*, so moving `baseline` in a PR cannot hide a raised entry.

`exclude` entries ending in `/` are directory prefixes; the others are `path.Match` globs tried against the whole path and the file name.

## Exit codes

`0` ok, `1` a file grew or a new file is over the limit (or the baseline was raised), `2` usage or I/O error.

## Limits of the counter

It is a character walker, not a parser: a Rust raw string containing a bare `"` or a JS regex literal holding a quote can misread a line. An unterminated ordinary string resets at the end of the line so one such line cannot corrupt the rest of the file.

## License

AGPL-3.0, see [LICENSE](LICENSE).
