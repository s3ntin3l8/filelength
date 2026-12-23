package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type baseline struct {
	Limit int            `json:"limit"`
	Note  string         `json:"note"`
	Files map[string]int `json:"files"`
}

func run(cfg config, baseRef string, strict, update, initBaseline bool) int {
	if strict && baseRef == "" {
		fmt.Fprintln(os.Stderr, "filelength: -strict needs -base: without a base ref the raised-entry check cannot run")
		return 2
	}
	counts, err := measure(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filelength:", err)
		return 2
	}
	if initBaseline {
		return writeInit(cfg, counts)
	}
	bl, err := readBaseline(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filelength:", err)
		return 2
	}
	res := evaluate(counts, bl)

	if baseRef != "" {
		raised, err := raisedAgainst(cfg, baseRef, strict, bl)
		if err != nil {
			fmt.Fprintln(os.Stderr, "filelength:", err)
			return 2
		}
		res.failures = append(res.failures, raised...)
	}

	if update {
		return writeUpdate(cfg, bl, res)
	}
	return report(bl, res)
}

// measure returns the code-line count of every measured tracked file.
func measure(cfg config) (map[string]int, error) {
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	counts := map[string]int{}
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" || cfg.excluded(name) || name == cfg.Baseline {
			continue
		}
		syn, ok := syntaxOf(name)
		if !ok {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			if os.IsNotExist(err) {
				continue // tracked but deleted in the working tree
			}
			return nil, err
		}
		if generated(src) {
			continue
		}
		counts[name] = countCodeLines(syn, src)
	}
	return counts, nil
}

// generated reports a generated-file marker in the file's first lines: a
// "Code generated ... DO NOT EDIT" or "@generated" line, or any comment line
// that says "generated" and "do not edit" in any case ("GENERATED - do not
// edit", "Auto-generated file. Do not edit.").
func generated(src []byte) bool {
	head := src
	if len(head) > 2048 {
		head = head[:2048]
	}
	for _, line := range bytes.Split(head, []byte("\n")) {
		l := bytes.TrimSpace(line)
		if bytes.Contains(l, []byte("Code generated")) && bytes.Contains(l, []byte("DO NOT EDIT")) {
			return true
		}
		if bytes.HasPrefix(bytes.TrimLeft(l, "/*# "), []byte("@generated")) {
			return true
		}
		if isComment(l) {
			low := bytes.ToLower(l)
			if bytes.Contains(low, []byte("generated")) && bytes.Contains(low, []byte("do not edit")) {
				return true
			}
		}
	}
	return false
}

// isComment reports whether a trimmed line starts a comment in any of the
// supported languages (C-style, hash, SQL). A block-comment continuation is
// "* text" or "*/"; a bare "*x" is a dereference, not a comment.
func isComment(l []byte) bool {
	if len(l) == 1 && l[0] == '*' {
		return true
	}
	for _, p := range []string{"//", "/*", "* ", "*/", "#", "--"} {
		if bytes.HasPrefix(l, []byte(p)) {
			return true
		}
	}
	return false
}

type failure struct {
	path   string
	detail string
}

type result struct {
	failures []failure
	// shrunk maps baselined files that now sit below their entry to their
	// current count; a count at or under the limit means the entry can go.
	shrunk map[string]int
	// stale lists baseline entries whose file no longer exists.
	stale []string
}

func evaluate(counts map[string]int, bl baseline) result {
	res := result{shrunk: map[string]int{}}
	for name, n := range counts {
		entry, listed := bl.Files[name]
		switch {
		case listed && n > entry:
			res.failures = append(res.failures, failure{name, fmt.Sprintf("grew from %d to %d code lines (its ceiling is the baseline entry, %d)", entry, n, entry)})
		case listed && n < entry:
			res.shrunk[name] = n
		case !listed && n > bl.Limit:
			res.failures = append(res.failures, failure{name, fmt.Sprintf("%d code lines is over the %d-line limit and the file is not in the baseline; split it, or put new code in a sibling file", n, bl.Limit)})
		}
	}
	for name := range bl.Files {
		if _, ok := counts[name]; !ok {
			res.stale = append(res.stale, name)
		}
	}
	sort.Strings(res.stale)
	sort.Slice(res.failures, func(i, j int) bool { return res.failures[i].path < res.failures[j].path })
	return res
}

// raisedAgainst compares the baseline with the one on the base ref and fails
// every entry that is new or higher: the ratchet only turns one way. The base
// baseline is found through the config as it was on the base ref, so a PR
// cannot dodge the check by moving the baseline path. A base without a
// baseline file (the PR that introduces the guard) has nothing to raise.
func raisedAgainst(cfg config, ref string, strict bool, bl baseline) ([]failure, error) {
	if err := exec.Command("git", "rev-parse", "--verify", "--quiet", ref+"^{commit}").Run(); err != nil {
		return nil, fmt.Errorf("base ref %q does not resolve; CI must fetch full history (fetch-depth: 0) and the base branch", ref)
	}
	// Compare against the fork point, not the tip: the default branch may have
	// lowered an entry since this branch started, and that is not this branch
	// raising it. In a PR's merge checkout the two are the same commit.
	out0, err := exec.Command("git", "merge-base", "HEAD", ref).Output()
	if err != nil {
		return nil, fmt.Errorf("no merge base between HEAD and %q; CI must fetch full history (fetch-depth: 0)", ref)
	}
	at := strings.TrimSpace(string(out0)) // the fork point; messages keep the caller's ref name
	oldPath, err := baselinePathAt(cfg, at)
	if err != nil {
		return nil, err
	}
	if !existsAt(at, oldPath) {
		if strict {
			return nil, fmt.Errorf("-strict: %s has no baseline at %s, so nothing can be compared; adopt the guard in a PR checked without -strict", ref, oldPath)
		}
		return nil, nil
	}
	out, err := exec.Command("git", "show", at+":"+oldPath).Output()
	if err != nil {
		return nil, fmt.Errorf("read %s on %s: %w", oldPath, ref, err)
	}
	var old baseline
	if err := json.Unmarshal(out, &old); err != nil {
		return nil, fmt.Errorf("%s on %s is not valid JSON: %w", oldPath, ref, err)
	}
	var fs []failure
	if old.Limit != 0 && bl.Limit > old.Limit {
		fs = append(fs, failure{cfg.Baseline, fmt.Sprintf("limit raised from %d to %d", old.Limit, bl.Limit)})
	}
	for name, n := range bl.Files {
		oldN, ok := old.Files[name]
		if !ok {
			fs = append(fs, failure{name, fmt.Sprintf("baseline entry added (%d); the baseline only records files that were already over the limit on %s", n, ref)})
		} else if n > oldN {
			fs = append(fs, failure{name, fmt.Sprintf("baseline entry raised from %d to %d", oldN, n)})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].path < fs[j].path })
	return fs, nil
}

// baselinePathAt returns where the baseline lived on ref: the "baseline" of the
// config file as committed there, or the default when there was none. An
// unreadable config on the base fails closed instead of guessing.
func baselinePathAt(cfg config, ref string) (string, error) {
	if !existsAt(ref, cfg.file) {
		return defaultBaseline, nil
	}
	out, err := exec.Command("git", "show", ref+":"+cfg.file).Output()
	if err != nil {
		return "", fmt.Errorf("read %s on %s: %w", cfg.file, ref, err)
	}
	var old struct {
		Baseline string `json:"baseline"`
	}
	if err := json.Unmarshal(out, &old); err != nil {
		return "", fmt.Errorf("%s on %s is not valid JSON: %w", cfg.file, ref, err)
	}
	if old.Baseline == "" {
		return defaultBaseline, nil
	}
	return old.Baseline, nil
}

// existsAt reports whether path is a blob on ref.
func existsAt(ref, path string) bool {
	return exec.Command("git", "cat-file", "-e", ref+":"+path).Run() == nil
}

func report(bl baseline, res result) int {
	if len(res.shrunk) > 0 {
		names := keys(res.shrunk)
		fmt.Printf("%d baselined file(s) shrank; run `filelength -update` to lower the ratchet:\n", len(names))
		for _, n := range names {
			fmt.Printf("  %s: %d -> %d\n", n, bl.Files[n], res.shrunk[n])
		}
	}
	if len(res.stale) > 0 {
		fmt.Printf("%d baseline entr(ies) point at a file that no longer exists (run `filelength -update`):\n", len(res.stale))
		for _, n := range res.stale {
			fmt.Println("  " + n)
		}
	}
	if len(res.failures) == 0 {
		fmt.Printf("OK - no file over %d code lines grew; %d file(s) still over the limit.\n", bl.Limit, stillOver(bl, res))
		return 0
	}
	fmt.Fprintf(os.Stderr, "filelength: %d problem(s)\n", len(res.failures))
	for _, f := range res.failures {
		fmt.Fprintf(os.Stderr, "  %s: %s\n", f.path, f.detail)
	}
	fmt.Fprintf(os.Stderr, "\nPut new code in a sibling file instead of growing a giant. Never raise a baseline entry.\n")
	return 1
}

// stillOver counts the baseline entries whose file exists and is still over
// the limit (a stale entry or one that shrank under it is about to go).
func stillOver(bl baseline, res result) int {
	stale := map[string]bool{}
	for _, n := range res.stale {
		stale[n] = true
	}
	n := 0
	for name := range bl.Files {
		if stale[name] {
			continue
		}
		if now, shrunk := res.shrunk[name]; shrunk && now <= bl.Limit {
			continue
		}
		n++
	}
	return n
}

func writeUpdate(cfg config, bl baseline, res result) int {
	if len(res.failures) > 0 {
		return report(bl, res)
	}
	for name, n := range res.shrunk {
		if n > bl.Limit {
			bl.Files[name] = n
		} else {
			delete(bl.Files, name)
		}
	}
	for _, name := range res.stale {
		delete(bl.Files, name)
	}
	if err := writeBaseline(cfg, bl); err != nil {
		fmt.Fprintln(os.Stderr, "filelength:", err)
		return 2
	}
	fmt.Printf("baseline updated: %d file(s) over the limit\n", len(bl.Files))
	return 0
}

func writeInit(cfg config, counts map[string]int) int {
	bl := baseline{
		Limit: cfg.Limit,
		Note: "The ratchet: each file already over the limit is recorded at its code-line count and may only shrink. " +
			"Entries are lowered or removed with `filelength -update`, never raised. " +
			"Code lines exclude blank and comment-only lines.",
		Files: map[string]int{},
	}
	for name, n := range counts {
		if n > bl.Limit {
			bl.Files[name] = n
		}
	}
	if err := writeBaseline(cfg, bl); err != nil {
		fmt.Fprintln(os.Stderr, "filelength:", err)
		return 2
	}
	fmt.Printf("wrote %s with %d file(s)\n", cfg.Baseline, len(bl.Files))
	return 0
}

func readBaseline(cfg config) (baseline, error) {
	raw, err := os.ReadFile(cfg.Baseline)
	if err != nil {
		return baseline{}, fmt.Errorf("read %s: %w (create it with -init)", cfg.Baseline, err)
	}
	var bl baseline
	if err := json.Unmarshal(raw, &bl); err != nil {
		return baseline{}, fmt.Errorf("%s is not valid JSON: %w", cfg.Baseline, err)
	}
	if bl.Limit == 0 {
		bl.Limit = cfg.Limit
	} else if cfg.limitSet && cfg.Limit != bl.Limit {
		return baseline{}, fmt.Errorf("limit %d in %s differs from the %d in %s; the baseline's limit is authoritative because -base guards it against being raised (lower it there, or re-run -init)", cfg.Limit, cfg.file, bl.Limit, cfg.Baseline)
	}
	if bl.Files == nil {
		bl.Files = map[string]int{}
	}
	return bl, nil
}

func writeBaseline(cfg config, bl baseline) error {
	raw, err := json.MarshalIndent(bl, "", "  ") // map keys are sorted
	if err != nil {
		return err
	}
	return os.WriteFile(cfg.Baseline, append(raw, '\n'), 0o644)
}

func keys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
