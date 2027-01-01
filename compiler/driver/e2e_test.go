package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func clangOK(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

func TestStdlibAndGenericsExample(t *testing.T) {
	opts := Options{}
	if !clangOK(opts.DefaultClang()) {
		t.Skip("clang is required")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "main.xmcpp")
	prog := `import std.math;
import std.string;
import std.collections;
import std.json;
import std.fs;
import std.error;

struct User {
    string name ` + "`json:\"name\"`" + `;
    i32 age ` + "`json:\"age\"`" + `;
}

T max<T>(T a, T b) where T: Comparable {
    if (a > b) { return a; }
    return b;
}

void main() {
    println(max(3, 9));
    println(sqrt(9.0));
    println(repeat("ab", 2));
    auto v = vector<i32>{3, 1, 2};
    sort(v);
    println(v[0]);
    auto u = User{"alice", 18};
    auto js = to_json(u);
    auto u2 = from_json<User>(js);
    println(u2.name);
    println(u2.age);
    println(from_json<i32>("42"));
    writeFile("/tmp/xm_e2e_fs.txt", "ok");
    println(readFile("/tmp/xm_e2e_fs.txt"));
}
`
	if err := os.WriteFile(src, []byte(prog), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Output = filepath.Join(dir, "main")
	res := Build(src, opts)
	if !res.Success {
		t.Fatalf("build failed:\n%s", res.Diag.String())
	}
	out, err := exec.Command(res.ExePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	got := strings.TrimSpace(string(out))
	want := "9\n3\nabab\n1\nalice\n18\n42\nok"
	if got != want {
		t.Fatalf("output mismatch:\n got %q\nwant %q", got, want)
	}
}

func runProg(t *testing.T, prog string) string {
	t.Helper()
	opts := Options{}
	if !clangOK(opts.DefaultClang()) {
		t.Skip("clang is required")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "main.xmcpp")
	if err := os.WriteFile(src, []byte(prog), 0o644); err != nil {
		t.Fatal(err)
	}
	opts.Output = filepath.Join(dir, "main")
	res := Build(src, opts)
	if !res.Success {
		t.Fatalf("build failed:\n%s", res.Diag.String())
	}
	out, err := exec.Command(res.ExePath).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestAuditFixesRuntime(t *testing.T) {
	got := runProg(t, `import std.json;
import std.error;

class Person {
public:
    Person() {}
    string name `+"`json:\"name\"`"+`;
    string nick `+"`json:\"nick,omitempty\"`"+`;
    string show() { return name; }
}

async i32 boom() {
    throw Error("bad");
}

void main() {
    Person p = Person();
    p.name = "ann";
    p.nick = "";
    println(to_json(p));
    auto q = from_json<Person>("{\"name\":\"bob\",\"nick\":\"b\"}");
    println(q.name);
    auto info = reflect(q);
    auto m = info.method("show");
    println(m.name());

    auto nums = vector<i32>{1, 2, 3};
    println(to_json(nums));
    auto nums2 = from_json<vector<i32>>("[4,5]");
    println(nums2.size());
    println(nums2[1]);

    auto rejected = Promise<i32>.reject(Error("no"));
    try {
        auto x = await rejected;
        println(x);
    } catch (Error e) {
        println(e.message());
    }

    auto bp = boom();
    try {
        auto y = await bp;
        println(y);
    } catch (Error e) {
        println(e.message());
    }

    auto ok = Promise<i32>.resolve(7);
    auto caught = ok.catch([](unknown e) { return 0; });
    println(await caught);

    vector<Promise<i32>> ps;
    ps.push(Promise<i32>.resolve(1));
    ps.push(Promise<i32>.resolve(2));
    auto all = Promise.all(ps);
    auto vs = await all;
    println(vs.size());

    yield;
    println("yield-ok");
}
`)
	want := "{\"name\":\"ann\"}\nbob\nshow\n[1,2,3]\n2\n5\nno\nbad\n7\n2\nyield-ok"
	if got != want {
		t.Fatalf("output mismatch:\n got %q\nwant %q", got, want)
	}
}
