package preprocess

import (
	"strings"
	"testing"

	"github.com/xmcpp/xmcpp/compiler/diag"
)

func processSrc(t *testing.T, src string, opts Options) (string, *diag.List) {
	t.Helper()
	list := &diag.List{}
	opts.Diag = list
	p := New(opts)
	res := p.Process(Input{Path: "test.xmcpp", Src: src})
	return res.Src, list
}

func mustContain(t *testing.T, src, needle string) {
	t.Helper()
	if !strings.Contains(src, needle) {
		t.Fatalf("expected %q in:\n%s", needle, src)
	}
}

func mustNotContain(t *testing.T, src, needle string) {
	t.Helper()
	if strings.Contains(src, needle) {
		t.Fatalf("did not expect %q in:\n%s", needle, src)
	}
}

func TestSystemDefinitionsInjected(t *testing.T) {
	p := New(Options{Platform: "macos", Arch: "aarch64"})
	defs := p.Defs()

	xm, ok := defs["__XMCPP__"]
	if !ok || xm.Int != 1 || xm.Priority != PriSystem {
		t.Fatalf("__XMCPP__ = %+v", xm)
	}
	ver, ok := defs["__VERSION__"]
	if !ok || ver.Int != VersionCode {
		t.Fatalf("__VERSION__ = %+v", ver)
	}
	plat, ok := defs["__PLATFORM__"]
	if !ok || plat.Kind != KindString || plat.Str != "macos" {
		t.Fatalf("__PLATFORM__ = %+v", plat)
	}
	arch, ok := defs["__ARCH__"]
	if !ok || arch.Kind != KindString || arch.Str != "aarch64" {
		t.Fatalf("__ARCH__ = %+v", arch)
	}
	if _, ok := defs["__DEBUG__"]; ok {
		t.Fatal("__DEBUG__ should be undefined in non-debug builds")
	}
}

func TestDebugDefinition(t *testing.T) {
	p := New(Options{Debug: true, Platform: "linux", Arch: "x86_64"})
	d, ok := p.Defs()["__DEBUG__"]
	if !ok || d.Int != 1 || d.Priority != PriSystem {
		t.Fatalf("__DEBUG__ = %+v ok=%v", d, ok)
	}
}

func TestHostPlatformMapping(t *testing.T) {
	p := New(Options{})
	plat := p.Defs()["__PLATFORM__"].Str
	arch := p.Defs()["__ARCH__"].Str
	if plat == "" || arch == "" {
		t.Fatalf("host platform/arch empty: %q %q", plat, arch)
	}
	if plat == "darwin" {
		t.Fatal("darwin should be reported as macos")
	}
	if arch == "amd64" || arch == "arm64" {
		t.Fatalf("arch should use xmcpp names, got %q", arch)
	}
}

func TestSystemDefsInConditionals(t *testing.T) {
	src := `
#ifdef __XMCPP__
keep_xmcpp
#endif
#ifdef __DEBUG__
drop_debug
#endif
#if __VERSION__ >= 100
keep_version
#endif
#if __PLATFORM__ == "macos"
keep_macos
#endif
#if __ARCH__ == "aarch64"
keep_arch
#endif
#if __PLATFORM__ == "linux"
drop_linux
#endif
`
	out, list := processSrc(t, src, Options{Platform: "macos", Arch: "aarch64"})
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	mustContain(t, out, "keep_xmcpp")
	mustContain(t, out, "keep_version")
	mustContain(t, out, "keep_macos")
	mustContain(t, out, "keep_arch")
	mustNotContain(t, out, "drop_debug")
	mustNotContain(t, out, "drop_linux")
}

func TestCannotOverrideSystemDefinitions(t *testing.T) {
	src := `
#define __XMCPP__ 0
#const __VERSION__ 1
#define __DEBUG__ 1
#define __PLATFORM__ "linux"
#define __ARCH__ "x86"
`
	_, list := processSrc(t, src, Options{Platform: "macos", Arch: "aarch64"})
	if !list.HasErrors() {
		t.Fatal("expected override errors")
	}
	text := list.String()
	for _, name := range []string{"__XMCPP__", "__VERSION__", "__DEBUG__", "__PLATFORM__", "__ARCH__"} {
		if !strings.Contains(text, name) {
			t.Fatalf("missing error for %s:\n%s", name, text)
		}
	}
}

func TestCLIDefineAndPriority(t *testing.T) {
	src := `
#define LEVEL 1
#if LEVEL == 2
keep_cli
#endif
#if LEVEL == 1
drop_source
#endif
#ifdef DEBUG
keep_debug_flag
#endif
#if NAME == "cli"
keep_cli_string
#endif
`
	out, list := processSrc(t, src, Options{
		Defines: map[string]string{
			"LEVEL": "2",
			"DEBUG": "",
			"NAME":  `"cli"`,
		},
	})
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	mustContain(t, out, "keep_cli")
	mustContain(t, out, "keep_debug_flag")
	mustContain(t, out, "keep_cli_string")
	mustNotContain(t, out, "drop_source")
}

func TestConstOutranksCLI(t *testing.T) {
	src := `
#const LEVEL 3
#if LEVEL == 3
keep_const
#endif
#if LEVEL == 2
drop_cli
#endif
`
	out, list := processSrc(t, src, Options{Defines: map[string]string{"LEVEL": "2"}})
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	mustContain(t, out, "keep_const")
	mustNotContain(t, out, "drop_cli")
}

func TestCLICannotOverrideSystemDefs(t *testing.T) {
	list := &diag.List{}
	p := New(Options{
		Diag:     list,
		Platform: "macos",
		Defines: map[string]string{
			"__XMCPP__":    "0",
			"__DEBUG__":    "1",
			"__PLATFORM__": `"linux"`,
			"__VERSION__":  "1",
			"__ARCH__":     `"x86"`,
		},
	})
	if !list.HasErrors() {
		t.Fatal("expected -D override errors")
	}
	if p.Defs()["__XMCPP__"].Int != 1 {
		t.Fatal("system __XMCPP__ was overridden")
	}
	if p.Defs()["__PLATFORM__"].Str != "macos" {
		t.Fatal("system __PLATFORM__ was overridden")
	}
	if _, ok := p.Defs()["__DEBUG__"]; ok {
		t.Fatal("-D should not inject __DEBUG__")
	}
}

func TestFeatureIntrinsic(t *testing.T) {
	src := `
if (feature("debug")) {
  keep_feature_call
}
if (feature("logging")) {
  maybe_logging
}
println("feature(\"debug\")");
#if feature("debug")
keep_feature_if
#endif
#if feature("logging")
drop_feature_if
#endif
`
	out, list := processSrc(t, src, Options{Features: map[string]bool{"debug": true}})
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	mustContain(t, out, "true")
	mustContain(t, out, "false")
	mustContain(t, out, `println("feature(\"debug\")")`)
	mustContain(t, out, "keep_feature_if")
	mustNotContain(t, out, "drop_feature_if")
	mustNotContain(t, out, `feature("debug")`)
}

func TestFeatureIndependentOfDefine(t *testing.T) {
	src := `
#ifdef debug
drop_define_feature
#endif
#if feature("debug")
keep_feature
#endif
`
	out, list := processSrc(t, src, Options{Features: map[string]bool{"debug": true}})
	if list.HasErrors() {
		t.Fatal(list.String())
	}
	mustContain(t, out, "keep_feature")
	mustNotContain(t, out, "drop_define_feature")
}

func TestFeatureRequiresStringLiteral(t *testing.T) {
	_, list := processSrc(t, `if (feature(debug)) {}`, Options{})
	if !list.HasErrors() {
		t.Fatal("expected feature() argument error")
	}
}

func TestParseDefineFlag(t *testing.T) {
	name, val := ParseDefineFlag("FOO")
	if name != "FOO" || val != "" {
		t.Fatalf("got %q %q", name, val)
	}
	name, val = ParseDefineFlag("FOO=2")
	if name != "FOO" || val != "2" {
		t.Fatalf("got %q %q", name, val)
	}
	name, val = ParseDefineFlag(`BAR="hi"`)
	if name != "BAR" || val != `"hi"` {
		t.Fatalf("got %q %q", name, val)
	}
}
