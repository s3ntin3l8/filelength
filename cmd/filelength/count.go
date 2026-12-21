package main

import (
	"bytes"
	"go/scanner"
	"go/token"
	"path"
	"strings"
)

// syntax describes the comment and string rules a file is counted with. Go is
// counted by the real Go scanner instead (see countGo).
type syntax struct {
	goScanner     bool
	lineComment   string // "//", "--" or "#"; empty for none
	blockComments bool   // /* ... */
	nestedBlock   bool   // block comments nest (Swift, Rust)
	quotes        string // characters that open a single-line string
	backtick      bool   // ` opens a multi-line string (JS, TS)
	triple        string // characters whose tripled form opens a multi-line string
	escapes       bool   // a backslash escapes the next character inside strings
	tripleEscapes bool   // ... and inside triple-quoted strings
}

var (
	cLike = syntax{lineComment: "//", blockComments: true, quotes: `'"`, escapes: true}

	syntaxByExt = map[string]syntax{
		".go":    {goScanner: true},
		".ts":    {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".tsx":   {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".js":    {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".jsx":   {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".mjs":   {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".cjs":   {lineComment: "//", blockComments: true, quotes: `'"`, backtick: true, escapes: true},
		".sql":   {lineComment: "--", blockComments: true, quotes: `'"`},
		".java":  {lineComment: "//", blockComments: true, quotes: `'"`, triple: `"`, escapes: true, tripleEscapes: true},
		".kt":    {lineComment: "//", blockComments: true, nestedBlock: true, quotes: `'"`, triple: `"`, escapes: true},
		".kts":   {lineComment: "//", blockComments: true, nestedBlock: true, quotes: `'"`, triple: `"`, escapes: true},
		".swift": {lineComment: "//", blockComments: true, nestedBlock: true, quotes: `"`, triple: `"`, escapes: true, tripleEscapes: true},
		// A Rust ' is as often a lifetime as a char literal, so it opens no
		// string. Raw strings holding a bare " are not recognised.
		".rs": {lineComment: "//", blockComments: true, nestedBlock: true, quotes: `"`, escapes: true},
		// Docstrings and other triple-quoted strings count as code.
		".py": {lineComment: "#", quotes: `'"`, triple: `'"`, escapes: true, tripleEscapes: true},
	}
)

// syntaxOf maps a file name to its counting rules. ok is false for a file the
// tool does not measure (unknown extension, type declarations, minified code).
func syntaxOf(name string) (s syntax, ok bool) {
	switch {
	case strings.HasSuffix(name, ".d.ts"), strings.HasSuffix(name, ".min.js"):
		return syntax{}, false
	}
	s, ok = syntaxByExt[path.Ext(name)]
	return s, ok
}

// countCodeLines returns the number of lines that carry code: not blank and
// not wholly a comment. A line with code and a trailing comment counts, and so
// does every line of a multi-line string (a raw SQL query in a Go file is
// code, however much it looks like a comment).
func countCodeLines(s syntax, src []byte) int {
	if s.goScanner {
		return countGo(src)
	}
	return countWalk(s, src)
}

// countGo uses the real Go scanner, so comments, raw strings and rune
// literals are classified exactly.
func countGo(src []byte) int {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var sc scanner.Scanner
	// A file that does not parse still gets counted from the tokens the
	// scanner could read: the guard must not turn a syntax error into a pass.
	sc.Init(file, src, func(token.Position, string) {}, 0)
	lines := map[int]struct{}{}
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.SEMICOLON && lit == "\n" {
			// The automatic semicolon sits at the end of a line that already
			// has a token on it (or after a comment); it is not code itself.
			continue
		}
		start := fset.Position(pos).Line
		end := start
		if tok == token.STRING || tok == token.CHAR {
			end = start + bytes.Count([]byte(lit), []byte("\n"))
		}
		for l := start; l <= end; l++ {
			lines[l] = struct{}{}
		}
	}
	return len(lines)
}

// countWalk is a small character state machine for every language but Go. It
// tracks line and block comments and string literals, so a "//" inside a
// string or URL is not a comment and a "/*" inside a glob string does not
// open a block comment that swallows the rest of the file.
func countWalk(s syntax, src []byte) int {
	var (
		count     int
		hasCode   bool
		depth     int  // open block comments
		inLine    bool // inside a line comment
		quote     byte // single-line string delimiter, or '`'; 0 outside a string
		triple    byte // delimiter of the open triple-quoted string; 0 outside one
		backslash bool
	)
	at := func(i int, str string) bool { return strings.HasPrefix(string(src[i:min(len(src), i+len(str))]), str) }
	endLine := func() {
		if hasCode {
			count++
		}
		hasCode = false
		inLine = false
		if quote != 0 && quote != '`' {
			// An ordinary string cannot span lines, so an unterminated one is
			// a regex literal or a stray quote the walker misread. Resetting
			// keeps one such line from corrupting the rest of the file.
			quote = 0
		}
		backslash = false
	}
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '\n' {
			endLine()
			continue
		}
		if inLine {
			continue
		}
		if depth > 0 {
			switch {
			case c == '*' && at(i, "*/"):
				depth--
				i++
			case s.nestedBlock && c == '/' && at(i, "/*"):
				depth++
				i++
			}
			continue
		}
		if triple != 0 {
			hasCode = true
			if backslash {
				backslash = false
			} else if c == '\\' && s.tripleEscapes {
				backslash = true
			} else if c == triple && i+2 < len(src) && src[i+1] == triple && src[i+2] == triple {
				triple = 0
				i += 2
			}
			continue
		}
		if quote != 0 {
			hasCode = true
			if backslash {
				backslash = false
				continue
			}
			if c == '\\' && s.escapes {
				backslash = true
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch {
		case c == ' ' || c == '\t' || c == '\r':
		case s.blockComments && c == '/' && at(i, "/*"):
			depth = 1
			i++
		case s.lineComment != "" && c == s.lineComment[0] && at(i, s.lineComment):
			inLine = true
		case strings.IndexByte(s.triple, c) >= 0 && at(i, string([]byte{c, c, c})):
			triple = c
			hasCode = true
			i += 2
		case strings.IndexByte(s.quotes, c) >= 0:
			quote = c
			hasCode = true
		case s.backtick && c == '`':
			quote = '`'
			hasCode = true
		default:
			hasCode = true
		}
	}
	if hasCode {
		count++
	}
	return count
}
