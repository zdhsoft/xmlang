package driver

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadProjectConfigAndResolve(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := `
[project]
name = "demo"
version = "0.1.0"
entry = "src/app.xmcpp"

[[targets]]
entry = "src/app.xmcpp"
output = "dist/app"

[[targets]]
entry = "src/server.xmcpp"
output = "dist/server"
`
	path := filepath.Join(dir, "xmcpp.toml")
	if err := os.WriteFile(path, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadProjectConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Name != "demo" || cfg.Version != "0.1.0" || cfg.Entry != "src/app.xmcpp" {
		t.Fatalf("project fields: %+v", cfg)
	}
	if len(cfg.Targets) != 2 {
		t.Fatalf("targets: %+v", cfg.Targets)
	}

	entries, outs := ResolveEntries(nil, cfg)
	if len(entries) != 2 {
		t.Fatalf("entries: %v", entries)
	}
	if filepath.Base(entries[0]) != "app.xmcpp" || filepath.Base(entries[1]) != "server.xmcpp" {
		t.Fatalf("entry names: %v", entries)
	}
	if filepath.Base(outs[entries[0]]) != "app" || filepath.Base(outs[entries[1]]) != "server" {
		t.Fatalf("outputs: %v", outs)
	}

	cli, _ := ResolveEntries([]string{"cli.xmcpp"}, cfg)
	if len(cli) != 1 || cli[0] != "cli.xmcpp" {
		t.Fatalf("cli override: %v", cli)
	}

	onlyProject := &ProjectConfig{Path: path, Entry: "src/app.xmcpp"}
	got, _ := ResolveEntries(nil, onlyProject)
	if len(got) != 1 || filepath.Base(got[0]) != "app.xmcpp" {
		t.Fatalf("project entry: %v", got)
	}

	found := FindProjectConfig(filepath.Join(src, "app.xmcpp"))
	if found != path {
		t.Fatalf("find config: %s", found)
	}
}
