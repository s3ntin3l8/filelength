package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a throwaway git repository the test runs in.
type repo struct{ t *testing.T }

func newRepo(t *testing.T) repo {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	r := repo{t}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.email", "t@example.com")
	r.git("config", "user.name", "t")
	r.git("config", "commit.gpgsign", "false")
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r repo) write(name, body string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
}

// goFile returns a Go file with n code lines.
func goFile(n int) string {
	var b strings.Builder
	b.WriteString("package a\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "var v%d = %d\n", i, i)
	}
	return b.String()
}

func mustConfig(t *testing.T, file string) config {
	t.Helper()
	cfg, err := loadConfig(file, false)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestInitCheckUpdate(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("big.go", goFile(9))
	r.write("small.go", goFile(3))
	r.commit("base")
	cfg := mustConfig(t, defaultConfig)

	if code := run(cfg, "", false, false, true); code != 0 {
		t.Fatalf("-init exit %d", code)
	}
	bl, err := readBaseline(cfg)
	if err != nil || bl.Limit != 5 || bl.Files["big.go"] != 9 || len(bl.Files) != 1 {
		t.Fatalf("baseline = %+v, err %v", bl, err)
	}
	if code := run(cfg, "", false, false, false); code != 0 {
		t.Fatalf("check exit %d", code)
	}

	// Growing the baselined file fails; shrinking it passes and -update lowers.
	r.write("big.go", goFile(10))
	if code := run(cfg, "", false, false, false); code != 1 {
		t.Fatalf("grown file: exit %d, want 1", code)
	}
	r.write("big.go", goFile(7))
	if code := run(cfg, "", false, true, false); code != 0 {
		t.Fatalf("-update exit %d", code)
	}
	if bl, _ = readBaseline(cfg); bl.Files["big.go"] != 7 {
		t.Fatalf("after -update: %+v", bl.Files)
	}
	// Shrunk under the limit: the entry goes.
	r.write("big.go", goFile(4))
	if code := run(cfg, "", false, true, false); code != 0 {
		t.Fatalf("-update exit %d", code)
	}
	if bl, _ = readBaseline(cfg); len(bl.Files) != 0 {
		t.Fatalf("entry should be gone: %+v", bl.Files)
	}
}

func TestBaseRefusesRaisedEntry(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("a.go", goFile(9))
	cfg := mustConfig(t, defaultConfig)
	r.git("add", "-A")
	run(cfg, "", false, false, true)
	r.commit("base")

	// Raising the entry in place (and the file with it) is refused.
	r.git("checkout", "-q", "-b", "pr")
	r.write("a.go", goFile(12))
	r.write(defaultBaseline, strings.Replace(mustRead(t, defaultBaseline), `"a.go": 9`, `"a.go": 12`, 1))
	if code := run(cfg, "main", false, false, false); code != 1 {
		t.Fatalf("raised entry: exit %d, want 1", code)
	}
}

func TestBaseRefusesRaisedEntryWhenBaselineMoves(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("a.go", goFile(9))
	r.git("add", "-A")
	run(mustConfig(t, defaultConfig), "", false, false, true)
	r.commit("base")

	// The PR points the config at a new baseline path that raises the entry:
	// the old baseline must still be found through the config on the base ref.
	r.git("checkout", "-q", "-b", "pr")
	r.write("a.go", goFile(12))
	r.write(".filelength.json", `{"limit": 5, "baseline": "sub/base.json"}`)
	r.write("sub/base.json", `{"limit": 5, "files": {"a.go": 12}}`)
	cfg := mustConfig(t, defaultConfig)
	if code := run(cfg, "main", false, false, false); code != 1 {
		t.Fatalf("moved baseline: exit %d, want 1", code)
	}
}

func TestBaseRefusesNewEntryAndPassesUnchanged(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("a.go", goFile(9))
	cfg := mustConfig(t, defaultConfig)
	r.git("add", "-A")
	run(cfg, "", false, false, true)
	r.commit("base")

	r.git("checkout", "-q", "-b", "pr")
	if code := run(cfg, "main", false, false, false); code != 0 {
		t.Fatalf("unchanged baseline: exit %d, want 0", code)
	}
	r.write("b.go", goFile(8))
	r.write(defaultBaseline, strings.Replace(mustRead(t, defaultBaseline), `"a.go": 9`, `"a.go": 9, "b.go": 8`, 1))
	if code := run(cfg, "main", false, false, false); code != 1 {
		t.Fatalf("new entry: exit %d, want 1", code)
	}
}

func TestBaseWithoutBaselineIsBootstrap(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("a.go", goFile(9))
	r.commit("base")
	r.git("checkout", "-q", "-b", "pr")
	cfg := mustConfig(t, defaultConfig)
	run(cfg, "", false, false, true)
	if code := run(cfg, "main", false, false, false); code != 0 {
		t.Fatalf("bootstrap: exit %d, want 0", code)
	}
}

func TestBaseUnresolvableRefIsAnError(t *testing.T) {
	r := newRepo(t)
	r.write("a.go", goFile(2))
	r.commit("base")
	cfg := mustConfig(t, defaultConfig)
	run(cfg, "", false, false, true)
	if code := run(cfg, "origin/nope", false, false, false); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}

func TestConfigLimitMustAgreeWithBaseline(t *testing.T) {
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 50}`)
	r.write(defaultBaseline, `{"limit": 5, "files": {}}`)
	r.write("a.go", goFile(9))
	r.commit("base")
	if _, err := readBaseline(mustConfig(t, defaultConfig)); err == nil {
		t.Fatal("a config limit that differs from the baseline's must be an error")
	}
	// No explicit config limit: the baseline's wins silently.
	r.write(".filelength.json", `{}`)
	bl, err := readBaseline(mustConfig(t, defaultConfig))
	if err != nil || bl.Limit != 5 {
		t.Fatalf("baseline = %+v, err %v", bl, err)
	}
}

func TestStillOverIgnoresStaleAndShrunk(t *testing.T) {
	bl := baseline{Limit: 10, Files: map[string]int{"a": 50, "b": 40, "c": 30, "gone": 20}}
	res := result{shrunk: map[string]int{"b": 9, "c": 15}, stale: []string{"gone"}}
	if got := stillOver(bl, res); got != 2 { // a, and c (shrunk but still over)
		t.Fatalf("stillOver = %d, want 2", got)
	}
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
