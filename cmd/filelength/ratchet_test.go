package main

import (
	"strings"
	"testing"
)

// Cases ported from mullion-session-manager's check-max-file-lines suite: the
// boundary of the ratchet (each side of the limit and of a baseline entry),
// what is and is not counted, and how the base ref is read.

// seeded makes a repo on main with limit 5, a baselined a.go (9 lines) and a
// small b.go, then returns it on a "pr" branch.
func seeded(t *testing.T) (repo, config) {
	t.Helper()
	r := newRepo(t)
	r.write(".filelength.json", `{"limit": 5}`)
	r.write("a.go", goFile(9))
	r.write("b.go", goFile(2))
	r.git("add", "-A")
	cfg := mustConfig(t, defaultConfig)
	run(cfg, "", false, false, true)
	r.commit("base")
	r.git("checkout", "-q", "-b", "pr")
	return r, cfg
}

func TestLimitBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines int
		want  int
	}{
		{"under the limit passes", 4, 0},
		{"exactly at the limit passes", 5, 0},
		{"one over fails as a new file", 6, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, cfg := seeded(t)
			r.write("new.go", goFile(tc.lines))
			r.commit("add")
			if got := run(cfg, "", false, false, false); got != tc.want {
				t.Fatalf("exit %d, want %d", got, tc.want)
			}
		})
	}
}

func TestBaselinedFileBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines int
		want  int
	}{
		{"below its entry passes", 8, 0},
		{"exactly at its entry passes", 9, 0},
		{"one past its entry fails", 10, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, cfg := seeded(t)
			r.write("a.go", goFile(tc.lines)) // measured from the working tree; no commit needed
			if got := run(cfg, "", false, false, false); got != tc.want {
				t.Fatalf("exit %d, want %d", got, tc.want)
			}
		})
	}
}

func TestShrunkAndStaleEntriesDoNotFail(t *testing.T) {
	r, cfg := seeded(t)
	r.write("a.go", goFile(7))
	r.commit("shrink")
	if got := run(cfg, "", false, false, false); got != 0 {
		t.Fatalf("shrunk entry: exit %d, want 0", got)
	}
	r.git("rm", "-q", "a.go")
	r.commit("delete")
	if got := run(cfg, "", false, false, false); got != 0 {
		t.Fatalf("stale entry: exit %d, want 0", got)
	}
}

func TestCommentsAndBlanksDoNotCountTowardTheLimit(t *testing.T) {
	r, cfg := seeded(t)
	var b strings.Builder
	b.WriteString(goFile(5))
	for i := 0; i < 40; i++ {
		b.WriteString("// a comment\n\n")
	}
	b.WriteString("/* a\n block\n comment */\n")
	r.write("noisy.go", b.String())
	r.commit("noisy")
	if got := run(cfg, "", false, false, false); got != 0 {
		t.Fatalf("5 code lines plus comments and blanks: exit %d, want 0", got)
	}
}

func TestOnlyTrackedFilesAreMeasured(t *testing.T) {
	r, cfg := seeded(t)
	// Untracked worktrees and build output are never scanned, and nested trees
	// (frontend, test) are.
	r.write(".wt/other/huge.go", goFile(50))
	if got := run(cfg, "", false, false, false); got != 0 {
		t.Fatalf("untracked file: exit %d, want 0", got)
	}
	r.write("frontend/src/deep/huge.ts", strings.Repeat("export const x = 1;\n", 30))
	r.git("add", "frontend") // stage only the nested file; .wt stays untracked
	if got := run(cfg, "", false, false, false); got != 1 {
		t.Fatalf("nested tracked file: exit %d, want 1", got)
	}
	r.git("rm", "-q", "--cached", "-r", "frontend")
	if got := run(cfg, "", false, false, false); got != 0 {
		t.Fatalf("only the untracked tree left: exit %d, want 0", got)
	}
}

func TestBaseIsTheForkPointNotTheTip(t *testing.T) {
	r, cfg := seeded(t)
	// main lowers a.go's entry while the branch is open and does not touch the rest.
	r.git("checkout", "-q", "main")
	r.write("a.go", goFile(7))
	r.git("add", "-A")
	run(cfg, "", false, true, false)
	r.commit("main shrinks a.go")
	r.git("checkout", "-q", "pr")

	// The branch still carries the old, higher entry: that is not a raise.
	r.write("b.go", goFile(3))
	r.commit("unrelated change")
	if got := run(cfg, "main", false, false, false); got != 0 {
		t.Fatalf("main lowered an entry the branch did not touch: exit %d, want 0", got)
	}
}

func TestBaseStillFailsWhenTheBranchRaisesAnEntry(t *testing.T) {
	r, cfg := seeded(t)
	r.git("checkout", "-q", "main")
	r.write("b.go", goFile(3))
	r.commit("main moves on")
	r.git("checkout", "-q", "pr")
	r.write("a.go", goFile(12))
	r.write(defaultBaseline, strings.Replace(mustRead(t, defaultBaseline), `"a.go": 9`, `"a.go": 12`, 1))
	r.commit("raise")
	if got := run(cfg, "main", false, false, false); got != 1 {
		t.Fatalf("branch raised an entry: exit %d, want 1", got)
	}
}

func TestBaseWithNoCommonHistoryIsAnError(t *testing.T) {
	r, cfg := seeded(t)
	r.git("checkout", "-q", "--orphan", "island")
	r.write("c.go", goFile(2))
	r.commit("unrelated history")
	r.git("checkout", "-q", "pr")
	if got := run(cfg, "island", false, false, false); got != 2 {
		t.Fatalf("no merge base: exit %d, want 2", got)
	}
}

func TestStrict(t *testing.T) {
	t.Run("needs a base ref", func(t *testing.T) {
		_, cfg := seeded(t)
		if got := run(cfg, "", true, false, false); got != 2 {
			t.Fatalf("exit %d, want 2", got)
		}
	})
	t.Run("passes when the check ran and nothing was raised", func(t *testing.T) {
		_, cfg := seeded(t)
		if got := run(cfg, "main", true, false, false); got != 0 {
			t.Fatalf("exit %d, want 0", got)
		}
	})
	t.Run("fails when the base has no baseline to compare with", func(t *testing.T) {
		r := newRepo(t)
		r.write(".filelength.json", `{"limit": 5}`)
		r.write("a.go", goFile(9))
		r.commit("base")
		r.git("checkout", "-q", "-b", "pr")
		cfg := mustConfig(t, defaultConfig)
		run(cfg, "", false, false, true)
		if got := run(cfg, "main", true, false, false); got != 2 {
			t.Fatalf("strict bootstrap: exit %d, want 2", got)
		}
		if got := run(cfg, "main", false, false, false); got != 0 {
			t.Fatalf("lenient bootstrap: exit %d, want 0", got)
		}
	})
	t.Run("still reports a real failure", func(t *testing.T) {
		r, cfg := seeded(t)
		r.write("a.go", goFile(10))
		r.commit("grow")
		if got := run(cfg, "main", true, false, false); got != 1 {
			t.Fatalf("exit %d, want 1", got)
		}
	})
}
