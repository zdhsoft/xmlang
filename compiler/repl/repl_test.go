package repl

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xmcpp/xmcpp/compiler/driver"
)

func testOptions() driver.Options {
	return driver.Options{
		StdlibRoot: filepath.Join("..", "..", "langlib"),
		RuntimeDir: filepath.Join("..", "..", "compiler", "runtime"),
		OptLevel:   "-O0",
	}
}

func clangAvailable(clang string) bool {
	if clang == "" {
		return false
	}
	if strings.ContainsRune(clang, os.PathSeparator) {
		st, err := os.Stat(clang)
		return err == nil && !st.IsDir()
	}
	_, err := exec.LookPath(clang)
	return err == nil
}

type harness struct {
	t      *testing.T
	sess   *Session
	out    bytes.Buffer
	errOut bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	opts := testOptions()
	if !clangAvailable(opts.DefaultClang()) {
		t.Skip("clang is required to run REPL tests")
	}
	h := &harness{t: t}
	sess, err := NewSession(opts, &h.out, &h.errOut)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	sess.SetTimeout(15 * time.Second)
	t.Cleanup(sess.Close)
	h.sess = sess
	return h
}

func (h *harness) eval(input string) EvalOutcome {
	h.t.Helper()
	h.out.Reset()
	h.errOut.Reset()
	return h.sess.Eval(input)
}

func (h *harness) expect(input, wantOut string) {
	h.t.Helper()
	out := h.eval(input)
	if !out.OK {
		h.t.Fatalf("Eval(%q) failed, stderr:\n%s", input, h.errOut.String())
	}
	if h.errOut.Len() > 0 {
		h.t.Fatalf("Eval(%q) wrote unexpected stderr:\n%s", input, h.errOut.String())
	}
	if got := h.out.String(); got != wantOut {
		h.t.Fatalf("Eval(%q) stdout = %q, want %q", input, got, wantOut)
	}
}

func (h *harness) expectErr(input, wantSubstr string) {
	h.t.Helper()
	out := h.eval(input)
	if out.OK {
		h.t.Fatalf("Eval(%q) succeeded, want error containing %q (stdout=%q)", input, wantSubstr, h.out.String())
	}
	if !strings.Contains(h.errOut.String(), wantSubstr) {
		h.t.Fatalf("Eval(%q) stderr = %q, want substring %q", input, h.errOut.String(), wantSubstr)
	}
}

func TestNeedsMore(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		{"", false},
		{"   ", false},
		{"1 + 2", false},
		{"1 +", true},
		{"i32 x = 1;", false},
		{"if (x) {", true},
		{"if (x)", true},
		{"do {", true},
		{"do { i++; }", true},
		{"do { i++; } while (i < 3)", false},
		{"do { i++; } while (i < 3);", false},
		{"class Foo", true},
		{"class Foo {", true},
		{"class Foo { i32 x; };", false},
		{"void f()", true},
		{"void f() {", true},
		{"void f() { return; }", false},
		{"/*", true},
		{"/* ok */", false},
		{"\"abc", true},
		{"\"abc\"", false},
		{"'a", true},
		{"'a'", false},
		{"`tmpl", true},
		{"`tmpl`", false},
		{"vector<i32> v = {1, 2};", false},
		{"auto [a, b] = [1, 2];", false},
		{"x = ", true},
	}
	for _, tc := range cases {
		if got := NeedsMore(tc.src); got != tc.want {
			t.Errorf("NeedsMore(%q) = %v, want %v", tc.src, got, tc.want)
		}
	}
}

func TestEvalExpressionsAndPrinting(t *testing.T) {
	h := newHarness(t)
	h.expect("1 + 2 * 3", "7\n")
	h.expect("true && !false", "true\n")
	h.expect("1.0 / 4.0", "0.25\n")
	h.expect(`"hi"`, "\"hi\"\n")
	h.expect(`"a\nb"`, "\"a\\nb\"\n")
	h.expect("10 / 5", "2\n")
	h.expect("-7", "-7\n")
	h.expect("enum Color { Red, Green, Blue }", "")
	h.expect("Color::Green", "Green\n")
	// Mutating expressions run silently.
	h.expect("i32 x = 1;", "")
	h.expect("x = 5;", "")
	h.expect("x++", "")
	h.expect("x", "6\n")
	h.expect("x += 4", "")
	h.expect("x", "10\n")
}

func TestEvalFunctionsRedefinitionAndOutOfClassMembers(t *testing.T) {
	h := newHarness(t)
	h.expect("i32 inc(i32 x) { return x + 1; }", "")
	h.expect("inc(4)", "5\n")
	// Function redefinition replaces the previous implementation only.
	h.expect("i32 inc(i32 x) { return x + 2; }", "")
	h.expect("inc(4)", "6\n")

	// Multiple declarations on one line are split so redefining one keeps the other.
	h.expect("i32 f1() { return 1; } i32 f2() { return 2; }", "")
	h.expect("f1() + f2()", "3\n")
	h.expect("i32 f1() { return 10; }", "")
	h.expect("f1() + f2()", "12\n")

	// Out-of-class member implementations and operator overloads can be redefined.
	h.expect("class P { public: i32 v; P(i32 a); i32 get() const; P operator+(P other) const; }", "")
	h.expect("P::P(i32 a) : v(a) {}", "")
	h.expect("i32 P::get() const { return v; }", "")
	h.expect("P P::operator+(P other) const { return P(v + other.v); }", "")
	h.expect("auto p = P(7);", "")
	h.expect("p.get()", "7\n")
	h.expect("(p + P(3)).get()", "10\n")
	h.expect("i32 P::get() const { return v * 2; }", "")
	h.expect("auto q = P(7);", "")
	h.expect("q.get()", "14\n")
	h.expect("P P::operator+(P other) const { return P(v * other.v); }", "")
	h.expect("(P(2) + P(3)).get()", "12\n")
}

func TestEvalClassesAndFieldDefaults(t *testing.T) {
	h := newHarness(t)
	// Default field initializers work with implicit constructors.
	h.expect("class Foo { public: i32 x = 3; i32 y = 4; };", "")
	h.expect("auto f = Foo();", "")
	h.expect("f.x + f.y", "7\n")
	h.expect("struct Bar { i32 a = 5; i32 b = 6; };", "")
	h.expect("auto b = Bar{1, 2};", "")
	h.expect("b.a * 10 + b.b", "12\n")

	// Explicit constructor initializer lists override field defaults.
	h.expect("class Baz { public: i32 x = 3; Baz(i32 v) : x(v + 1) {} };", "")
	h.expect("auto z = Baz(10);", "")
	h.expect("z.x", "11\n")
}

func TestEvalScopingShadowing(t *testing.T) {
	h := newHarness(t)
	h.expect("i32 x = 1;", "")
	h.expect("{ auto x = 2; println(x); }", "2\n")
	// The block-local `x` must not overwrite or shadow the top-level variable.
	h.expect("x", "1\n")
	h.expect("{ auto x = 5; x = x + 1; }", "")
	h.expect("x", "1\n")
}

func TestEvalContainersDestructuringAndUnknown(t *testing.T) {
	h := newHarness(t)
	h.expect("array<i32, 3> arr;", "")
	h.expect("arr.size()", "3\n")
	h.expect("vector<i32> v = {3, 1, 2};", "")
	h.expect("v.size()", "3\n")
	h.expect("v[1]", "1\n")
	h.expect("v.contains(2)", "true\n")
	h.expect("map<string, i32> m; m[\"k\"] = 9;", "")
	h.expect("m[\"k\"]", "9\n")
	h.expect("m.get(\"missing\")", "nil\n")
	h.expect("set<i32> s; s.add(1); s.add(1); s.size()", "1\n")
	h.expect("optional<i32> o = nil; o.value_or(42)", "42\n")

	// Destructuring declarations persist as variables.
	h.expect("auto [a, b] = [3, 4];", "")
	h.expect("a + b", "7\n")
	h.expect("struct Point { i32 x; i32 y; };", "")
	h.expect("const {x, y} = Point{8, 9};", "")
	h.expect("x * 10 + y", "89\n")

	// Tuple literals bound to a variable keep their boxed representation and
	// can be destructured by position (regression: raw-vector mismatch SIGSEGV).
	h.expect("auto pair = [7, 8];", "")
	h.expect("auto [p1, p2] = pair;", "")
	h.expect("p1 + p2", "15\n")
	h.expect(`string s1 = "ab";`, "")
	h.expect(`auto [s2, s3] = [s1 + "!", "x" + "y"];`, "")
	h.expect("s2 + s3", `"ab!xy"`+"\n")

	// Dynamic inspection on `unknown`.
	h.expect(`unknown u = 42;`, "")
	h.expect("u.is<i32>()", "true\n")
	h.expect("u.is<string>()", "false\n")
	h.expect("auto vu = u.as<i32>();", "")
	h.expect("vu.value_or(0)", "42\n")
	h.expect(`unknown us = "hi";`, "")
	h.expect("us.is<string>()", "true\n")
	h.expect("auto vs = us.as<string>();", "")
	h.expect("vs.value_or(\"none\")", "\"hi\"\n")
}

func TestEvalClosuresAndLambdas(t *testing.T) {
	h := newHarness(t)
	h.expect("i32 k = 10;", "")
	h.expect("auto mul = [=](i32 x) -> i32 { return x * k; };", "")
	h.expect("mul(4)", "40\n")
	h.expect("auto inc = [&]() { k = k + 1; };", "")
	h.expect("inc()", "")
	h.expect("k", "11\n")
}

func TestEvalImportsAndOutputMuting(t *testing.T) {
	h := newHarness(t)
	h.expect("import std.io;", "")
	// Duplicate imports are harmless.
	h.expect("import std.io;", "")
	// Side effects from committed statements are muted when replayed on later turns.
	h.expect(`println("hi")`, "hi\n")
	h.expect("1 + 2", "3\n")
	h.expect("i32 x = 1;", "")
	h.expect("x", "1\n")
}

func TestEvalErrorRecovery(t *testing.T) {
	h := newHarness(t)
	h.expect("i32 x = 1;", "")
	h.expectErr("1 +", "")
	h.expect("x", "1\n")
	h.expectErr(`println(unknown_name)`, "undefined")
	h.expect("x", "1\n")
	h.expectErr("class Broken { public: i32 a; ", "error")
	h.expect("x", "1\n")
	h.expectErr("i32 x = 2;", "redefinition")
	h.expect("x", "1\n")
	h.expectErr("void main() {}", "main")
}

func TestMetaCommands(t *testing.T) {
	h := newHarness(t)
	h.expect("i32 x = 7;", "")
	h.expect("i32 add(i32 a, i32 b) { return a + b; }", "")
	h.expect("add(1, 2)", "3\n")

	if out := h.eval(".vars"); !out.OK || !strings.Contains(h.out.String(), "x: i32") {
		t.Fatalf(".vars output = %q, want x: i32", h.out.String())
	}
	if out := h.eval(".funcs"); !out.OK || !strings.Contains(h.out.String(), "i32 add(a: i32, b: i32)") {
		t.Fatalf(".funcs output = %q, want add signature", h.out.String())
	}
	if out := h.eval(".src"); !out.OK || !strings.Contains(h.out.String(), "i32 x = 7;") || !strings.Contains(h.out.String(), "add(1, 2)") {
		t.Fatalf(".src output = %q, want committed source", h.out.String())
	}
	if out := h.eval(".help"); !out.OK || !strings.Contains(h.out.String(), ".vars") {
		t.Fatalf(".help output = %q", h.out.String())
	}
	if out := h.eval(".bogus"); out.OK || !strings.Contains(h.errOut.String(), "unknown command") {
		t.Fatalf(".bogus outcome=%+v stderr=%q", out, h.errOut.String())
	}
	if strings.TrimSpace(h.sess.Source()) == "" {
		t.Fatal("Source() should be non-empty before .clear")
	}
	if out := h.eval(".clear"); !out.OK || !strings.Contains(h.out.String(), "session cleared") {
		t.Fatalf(".clear output = %q", h.out.String())
	}
	if strings.TrimSpace(h.sess.Source()) != "" || len(h.sess.Vars()) != 0 {
		t.Fatal(".clear should reset source and variables")
	}
	if out := h.eval(".exit"); !out.OK || !out.Exit {
		t.Fatalf(".exit outcome = %+v, want Exit", out)
	}
	if out := h.eval(".quit"); !out.OK || !out.Exit {
		t.Fatalf(".quit outcome = %+v, want Exit", out)
	}
}

func TestRunWithIO(t *testing.T) {
	opts := testOptions()
	if !clangAvailable(opts.DefaultClang()) {
		t.Skip("clang is required to run REPL tests")
	}
	script := strings.Join([]string{
		"i32 x = 2",
		"x + 3",
		"void greet()",
		"{",
		`    println("hi");`,
		"}",
		"greet()",
		".exit",
	}, "\n") + "\n"
	var out, errOut bytes.Buffer
	code := RunWithIO(opts, strings.NewReader(script), &out, &errOut, true)
	if code != 0 {
		t.Fatalf("RunWithIO exit code = %d, stderr:\n%s", code, errOut.String())
	}
	if errOut.Len() > 0 {
		t.Fatalf("unexpected stderr:\n%s", errOut.String())
	}
	got := out.String()
	for _, want := range []string{primaryPrompt, continuationPrompt, "5\n", "hi\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("RunWithIO output missing %q:\n%s", want, got)
		}
	}
	// Non-interactive mode should not print prompts.
	out.Reset()
	errOut.Reset()
	code = RunWithIO(opts, strings.NewReader("1 + 1\n"), &out, &errOut, false)
	if code != 0 || errOut.Len() > 0 || out.String() != "2\n" {
		t.Fatalf("non-interactive RunWithIO: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}
