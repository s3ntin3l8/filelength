// Command filelength is a file-size guardrail: no tracked source file may grow
// past a code-line ceiling.
//
// It is a ratchet, not a flat threshold. Files already over the limit are
// recorded in a baseline file at their current size and may only shrink; every
// other file must stay at or under the limit. Counting is code lines (not
// blank, not wholly a comment) over the tracked files of the languages it
// knows, tests included. Files with a "Code generated ... DO NOT EDIT" or
// "@generated" header (or a comment saying generated and do not edit), .d.ts
// and .min.js files, and the configured excludes are not measured.
//
//	filelength                    check (the pre-commit hook)
//	filelength -base origin/main  also refuse a raised baseline (CI)
//	filelength -base origin/main -strict
//	                              ...and fail when that check cannot run (CI)
//	filelength -update            lower or remove baseline entries that shrank
//	filelength -init              write the first baseline from the tree
//	filelength -version
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	var (
		cfgPath = flag.String("config", defaultConfig, "config file (optional when left at the default)")
		base    = flag.String("base", "", "git ref of the default branch; the baseline may not be raised relative to it")
		strict  = flag.Bool("strict", false, "fail instead of passing when the raised-entry check cannot run: needs -base, and a baseline on that ref (CI)")
		update  = flag.Bool("update", false, "lower or remove baseline entries for files that shrank")
		init_   = flag.Bool("init", false, "write a fresh baseline from the current tree")
		showVer = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}
	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	cfg, err := loadConfig(*cfgPath, explicit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "filelength:", err)
		os.Exit(2)
	}
	os.Exit(run(cfg, *base, *strict, *update, *init_))
}
