package loader

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/preprocess"
)

func TestLoaderAppliesDefinesFeaturesAndDebug(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.xmcpp")
	src := `
#ifdef __DEBUG__
void debug_only() {}
#endif
#if LEVEL == 2
void level_ok() {}
#endif
void main() {
  if (feature("logging")) {
    println("on");
  }
}
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	list := &diag.List{}
	stdlib := ""
	if wd, err := os.Getwd(); err == nil {
		stdlib = filepath.Join(wd, "..", "..", "langlib")
	}
	l := New(Options{
		ProjectRoot: dir,
		StdlibRoot:  stdlib,
		PreprocessOpts: preprocess.Options{
			Defines:  map[string]string{"LEVEL": "2"},
			Features: map[string]bool{"logging": true},
			Debug:    true,
			Platform: "macos",
			Arch:     "aarch64",
		},
	}, list)
	m := l.LoadEntry(path)
	if m == nil {
		t.Fatal("load failed")
	}
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	if !strings.Contains(m.Src, "debug_only") {
		t.Fatalf("debug branch dropped:\n%s", m.Src)
	}
	if !strings.Contains(m.Src, "level_ok") {
		t.Fatalf("-D LEVEL did not apply:\n%s", m.Src)
	}
	if !strings.Contains(m.Src, "true") {
		t.Fatalf("feature(\"logging\") was not expanded:\n%s", m.Src)
	}
	if !l.Proc.HasFeature("logging") {
		t.Fatal("feature map missing logging")
	}
	if _, ok := l.Proc.Defs()["__DEBUG__"]; !ok {
		t.Fatal("__DEBUG__ missing in debug build")
	}
}
