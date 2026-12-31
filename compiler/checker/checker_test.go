package checker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
)

func checkSource(t *testing.T, files map[string]string, entry string) *diag.List {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list := &diag.List{}
	stdlib := filepath.Join("..", "..", "langlib")
	l := loader.New(loader.Options{ProjectRoot: dir, StdlibRoot: stdlib}, list)
	if m := l.LoadEntry(filepath.Join(dir, entry)); m == nil {
		t.Fatalf("failed to load entry: %s", list.String())
	}
	Check(l, list)
	return list
}

func TestOutOfClassMemberImplementation(t *testing.T) {
	src := `class Counter {
public:
    Counter(i32 v);
    ~Counter();
    i32 get() const;
    void add(i32 n);
    Counter operator+(Counter other) const;
private:
    i32 value;
};

Counter::Counter(i32 v) : value(v) {}
Counter::~Counter() {}
i32 Counter::get() const { return value; }
void Counter::add(i32 n) { value += n; }
Counter Counter::operator+(Counter other) const { return Counter(value + other.value); }

void main() {
    auto c = Counter(1);
    c.add(2);
    auto d = Counter(3);
    auto e = c + d;
    println(e.get());
}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	if list.HasErrors() {
		t.Fatalf("unexpected diagnostics:\n%s", list.String())
	}
}

func TestOutOfClassUnknownClass(t *testing.T) {
	src := `void Ghost::run() {}
void main() {}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	assertDiag(t, list, `cannot implement member of unknown class "Ghost"`)
}

func TestOutOfClassMissingDeclaration(t *testing.T) {
	src := `class Point {
public:
    Point(i32 x);
private:
    i32 x;
};
Point::Point(i32 x) : x(x) {}
void Point::missing() {}
void main() {}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	assertDiag(t, list, `class "Point" has no member named "missing" to implement`)
}

func TestOutOfClassSignatureMismatch(t *testing.T) {
	src := `class Point {
public:
    Point(i32 x);
    i32 get() const;
private:
    i32 x;
};
Point::Point(i32 x) : x(x) {}
i32 Point::get(i32 y) const { return x; }
void main() {}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	assertDiag(t, list, `out-of-class definition of "Point::get" does not match any declaration in class "Point"`)
}

func TestOutOfClassRedefinition(t *testing.T) {
	src := `class Point {
public:
    Point(i32 x) : x(x) {}
private:
    i32 x;
};
Point::Point(i32 x) : x(x) {}
void main() {}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	assertDiag(t, list, `redefinition of "Point::Point"`)
}

func TestOutOfClassCrossFileRejected(t *testing.T) {
	files := map[string]string{
		"point.xmcpp": `export class Point {
public:
    Point(i32 x);
    i32 get() const;
private:
    i32 x;
};
`,
		"main.xmcpp": `import "./point";
Point::Point(i32 x) : x(x) {}
i32 Point::get() const { return x; }
void main() {}
`,
	}
	list := checkSource(t, files, "main.xmcpp")
	assertDiag(t, list, `out-of-class implementation of "Point::Point" must be in the same file as class "Point"`)
	assertDiag(t, list, `out-of-class implementation of "Point::get" must be in the same file as class "Point"`)
}

func TestOutOfClassBeforeClassDeclaration(t *testing.T) {
	// Out-of-class definitions may appear before the class declaration in the
	// same file as well (types are registered in a first pass).
	src := `void main() {
    auto c = Counter(2);
    println(c.get());
}
i32 Counter::get() const { return value; }
Counter::Counter(i32 v) : value(v) {}
class Counter {
public:
    Counter(i32 v);
    i32 get() const;
private:
    i32 value;
};
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	if list.HasErrors() {
		t.Fatalf("unexpected diagnostics:\n%s", list.String())
	}
}

func assertDiag(t *testing.T, list *diag.List, want string) {
	t.Helper()
	for _, d := range list.Items {
		if strings.Contains(d.Message, want) {
			return
		}
	}
	t.Fatalf("missing diagnostic %q; got:\n%s", want, list.String())
}

func TestDestructureAssignmentGlobals(t *testing.T) {
	src := `vector<i32> v = {4, 5, 6};
i32 p = 0;
i32 q = 0;
i32 r = 0;
void main() {
    [p, q, r] = v;
    println(p);
    println(q);
    println(r);
}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	if list.HasErrors() {
		t.Fatalf("unexpected diagnostics:\n%s", list.String())
	}
}

func TestDestructureTypedTupleDeclaration(t *testing.T) {
	src := `[i32, i32] pair() { return [3, 4]; }
void main() {
    [i32, i32] [a, b] = pair();
    println(a);
    println(b);
}
`
	list := checkSource(t, map[string]string{"main.xmcpp": src}, "main.xmcpp")
	if list.HasErrors() {
		t.Fatalf("unexpected diagnostics:\n%s", list.String())
	}
}
