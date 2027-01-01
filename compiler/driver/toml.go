package driver

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// ProjectConfig is the parsed xmcpp.toml document.
type ProjectConfig struct {
	Name    string
	Version string
	Entry   string
	Targets []TargetConfig
	Path    string
}

// TargetConfig is one [[targets]] entry.
type TargetConfig struct {
	Entry  string
	Output string
}

// FindProjectConfig walks upward from start looking for xmcpp.toml.
func FindProjectConfig(start string) string {
	if start == "" {
		start, _ = os.Getwd()
	}
	dir := start
	if st, err := os.Stat(start); err != nil || !st.IsDir() {
		dir = filepath.Dir(start)
	}
	for i := 0; i < 16; i++ {
		cand := filepath.Join(dir, "xmcpp.toml")
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// LoadProjectConfig parses a minimal TOML subset used by xmcpp.toml:
// [project] keys and repeated [[targets]] tables with string values.
func LoadProjectConfig(path string) (*ProjectConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg := &ProjectConfig{Path: path}
	section := ""
	var cur *TargetConfig
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "[project]" {
			section = "project"
			cur = nil
			continue
		}
		if line == "[[targets]]" {
			section = "targets"
			cfg.Targets = append(cfg.Targets, TargetConfig{})
			cur = &cfg.Targets[len(cfg.Targets)-1]
			continue
		}
		key, val, ok := splitKV(line)
		if !ok {
			continue
		}
		switch section {
		case "project":
			switch key {
			case "name":
				cfg.Name = val
			case "version":
				cfg.Version = val
			case "entry":
				cfg.Entry = val
			}
		case "targets":
			if cur == nil {
				continue
			}
			switch key {
			case "entry":
				cur.Entry = val
			case "output":
				cur.Output = val
			}
		}
	}
	return cfg, sc.Err()
}

func splitKV(line string) (string, string, bool) {
	eq := strings.Index(line, "=")
	if eq <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(line[:eq])
	val := strings.TrimSpace(line[eq+1:])
	val = strings.Trim(val, `"'`)
	return key, val, key != ""
}

// ResolveEntries applies xmcpp.toml defaults. CLI files override config.
// [[targets]] wins over [project].entry when the CLI did not name files.
func ResolveEntries(cliFiles []string, cfg *ProjectConfig) (entries []string, outputs map[string]string) {
	outputs = map[string]string{}
	if len(cliFiles) > 0 {
		return cliFiles, outputs
	}
	if cfg == nil {
		return nil, outputs
	}
	base := filepath.Dir(cfg.Path)
	if len(cfg.Targets) > 0 {
		for _, t := range cfg.Targets {
			if t.Entry == "" {
				continue
			}
			ent := t.Entry
			if !filepath.IsAbs(ent) {
				ent = filepath.Join(base, ent)
			}
			entries = append(entries, ent)
			if t.Output != "" {
				out := t.Output
				if !filepath.IsAbs(out) {
					out = filepath.Join(base, out)
				}
				outputs[ent] = out
			}
		}
		return entries, outputs
	}
	if cfg.Entry != "" {
		ent := cfg.Entry
		if !filepath.IsAbs(ent) {
			ent = filepath.Join(base, ent)
		}
		return []string{ent}, outputs
	}
	return nil, outputs
}
