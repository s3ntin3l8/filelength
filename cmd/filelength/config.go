package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
)

const (
	defaultLimit    = 1200
	defaultConfig   = ".filelength.json"
	defaultBaseline = ".filelength-baseline.json"
)

// defaultExcludes are vendored trees no project wants measured.
var defaultExcludes = []string{"third_party/", "vendor/", "node_modules/"}

// config is the optional per-repo .filelength.json. Every field has a default,
// so a repo with no config file gets a 1200-line limit and the baseline at
// .filelength-baseline.json.
type config struct {
	// file is the path the config was read from (set by loadConfig), so -base
	// can read the same file on the base ref.
	file string
	// limitSet records that the config file named a limit explicitly.
	limitSet bool
	// Limit seeds the baseline's limit on -init. Afterwards the baseline's own
	// "limit" is authoritative (it is the value -base guards against raising),
	// and a config limit that disagrees with it is an error.
	Limit int `json:"limit"`
	// Baseline is the path of the ratchet file, relative to the repo root.
	Baseline string `json:"baseline"`
	// Exclude lists paths that are never measured: an entry ending in "/" is a
	// directory prefix, any other entry is a glob matched against the whole path
	// and against the file name (path.Match syntax).
	Exclude []string `json:"exclude"`
}

func loadConfig(file string, explicit bool) (config, error) {
	cfg := config{file: file}
	raw, err := os.ReadFile(file)
	switch {
	case err == nil:
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return cfg, fmt.Errorf("%s: %w", file, err)
		}
	case os.IsNotExist(err) && !explicit:
	default:
		return cfg, err
	}
	cfg.limitSet = cfg.Limit != 0
	if cfg.Limit == 0 {
		cfg.Limit = defaultLimit
	}
	if cfg.Limit < 0 {
		return cfg, fmt.Errorf("%s: limit must be positive", file)
	}
	if cfg.Baseline == "" {
		cfg.Baseline = defaultBaseline
	}
	for _, e := range cfg.Exclude {
		if !strings.HasSuffix(e, "/") {
			if _, err := path.Match(e, ""); err != nil {
				return cfg, fmt.Errorf("%s: bad exclude glob %q: %w", file, e, err)
			}
		}
	}
	return cfg, nil
}

// excluded reports whether name is never measured.
func (c config) excluded(name string) bool {
	for _, p := range append(append([]string{}, defaultExcludes...), c.Exclude...) {
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(name, p) || strings.Contains(name, "/"+p) {
				return true
			}
			continue
		}
		if ok, _ := path.Match(p, name); ok {
			return true
		}
		if ok, _ := path.Match(p, path.Base(name)); ok {
			return true
		}
	}
	return false
}
