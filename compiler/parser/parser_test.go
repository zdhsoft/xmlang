package parser

import (
	"strings"
	"testing"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/lexer"
)

// parseSrc parses src and fails the test if any syntax diagnostic was emitted.
func parseSrc(t *testing.T, src string) *ast.File {
	t.Helper()
	list := &diag.List{}
	f := Parse("test.xmcpp", src, list)
	if list.HasErrors() {
		var msgs []string
		for _, d := range list.Items {
			if d.Severity == diag.Error {
				msgs = append(msgs, d.String())
			}
		}
		t.Fatalf("unexpected parse errors for source:\n%s\n%s", src, strings.Join(msgs, "\n"))
	}
	return f
}

// funcBody parses a single free function and returns its body block.
func funcBody(t *testing.T, src string) *ast.BlockStmt {
	t.Helper()
	f := parseSrc(t, src)
	if len(f.Decls) != 1 {
		t.Fatalf("expected 1 decl, got %d", len(f.Decls))
	}
	fd, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fd.Body == nil {
		t.Fatalf("expected function with body, got %T", f.Decls[0])
	}
	return fd.Body
}

// stmtsOf parses `void main() { ... }` and returns the body statements.
func stmtsOf(t *testing.T, body string) []ast.Stmt {
	t.Helper()
	return funcBody(t, "void main() {\n"+body+"\n}").Stmts
}

func exprOf(t *testing.T, expr string) ast.Expr {
	t.Helper()
	stmts := stmtsOf(t, expr+";")
	if len(stmts) != 1 {
		t.Fatalf("expected 1 statement for %q, got %d", expr, len(stmts))
	}
	es, ok := stmts[0].(*ast.ExprStmt)
	if !ok {
		t.Fatalf("expected ExprStmt for %q, got %T", expr, stmts[0])
	}
	return es.X
}

// ---------------------------------------------------------------------------
// 基础与验收用例
// ---------------------------------------------------------------------------

func TestParseHelloWorld(t *testing.T) {
	f := parseSrc(t, `void main() { println("hello"); }`)
	if len(f.Decls) != 1 {
		t.Fatalf("want 1 decl, got %d", len(f.Decls))
	}
	fd, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("want FuncDecl, got %T", f.Decls[0])
	}
	if fd.Name != "main" || fd.ReturnType == nil || fd.ReturnType.Name != "void" {
		t.Fatalf("unexpected func decl: %+v", fd)
	}
	if fd.Body == nil || len(fd.Body.Stmts) != 1 {
		t.Fatalf("want 1 body stmt, got %+v", fd.Body)
	}
	es := fd.Body.Stmts[0].(*ast.ExprStmt)
	call := es.X.(*ast.CallExpr)
	if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "println" {
		t.Fatalf("expected println call, got %T", call.Fun)
	}
	if len(call.Args) != 1 {
		t.Fatalf("want 1 arg, got %d", len(call.Args))
	}
	lit, ok := call.Args[0].Value.(*ast.StringLit)
	if !ok || lit.Value != "hello" {
		t.Fatalf("expected string arg \"hello\", got %#v", call.Args[0].Value)
	}
}

func TestParseImports(t *testing.T) {
	f := parseSrc(t, `import std.io;
import math as m;
import { add, sub as minus } from util.math;
import "./local/path";
void main() {}
`)
	if len(f.Imports) != 4 {
		t.Fatalf("want 4 imports, got %d", len(f.Imports))
	}
	if f.Imports[0].Path != "std.io" {
		t.Fatalf("import[0] = %q", f.Imports[0].Path)
	}
	if f.Imports[1].Path != "math" || f.Imports[1].Alias != "m" {
		t.Fatalf("import[1] = %+v", f.Imports[1])
	}
	sel := f.Imports[2]
	if !sel.Selective || sel.Path != "util.math" || len(sel.Items) != 2 {
		t.Fatalf("import[2] = %+v", sel)
	}
	if sel.Items[0].Name != "add" || sel.Items[1].Name != "sub" || sel.Items[1].Alias != "minus" {
		t.Fatalf("selective items = %+v", sel.Items)
	}
	if f.Imports[3].Path != "./local/path" {
		t.Fatalf("import[3] = %q", f.Imports[3].Path)
	}
}

func TestParseModuleDerivedFromPath(t *testing.T) {
	list := &diag.List{}
	f := Parse("dir/sub/hello.xmcpp", "void main() {}", list)
	if f.Module != "hello" {
		t.Fatalf("derived module = %q, want hello", f.Module)
	}
}

func TestParseExportList(t *testing.T) {
	f := parseSrc(t, `export { foo, bar as baz };
void foo() {}
void bar() {}
`)
	if len(f.Exports) != 1 || len(f.Exports[0].Items) != 2 {
		t.Fatalf("exports = %+v", f.Exports)
	}
	if f.Exports[0].Items[1].Alias != "baz" {
		t.Fatalf("alias = %q", f.Exports[0].Items[1].Alias)
	}
}

// ---------------------------------------------------------------------------
// 表达式解析（含 ?.、??、.. / ..=、...、lambda、初始化列表）
// ---------------------------------------------------------------------------

func TestParseOperatorPrecedence(t *testing.T) {
	// 1 + 2 * 3 == 7 && true || false  =>  (((1 + (2 * 3)) == 7) && true) || false
	e := exprOf(t, "1 + 2 * 3 == 7 && true || false")
	or, ok := e.(*ast.BinaryExpr)
	if !ok || or.Op != "||" {
		t.Fatalf("root = %#v", e)
	}
	if _, ok := or.R.(*ast.BoolLit); !ok {
		t.Fatalf("right of || should be bool literal, got %T", or.R)
	}
	and := or.L.(*ast.BinaryExpr)
	if and.Op != "&&" {
		t.Fatalf("left of || should be &&, got %s", and.Op)
	}
	eq := and.L.(*ast.BinaryExpr)
	if eq.Op != "==" {
		t.Fatalf("left of && should be ==, got %s", eq.Op)
	}
	add := eq.L.(*ast.BinaryExpr)
	if add.Op != "+" {
		t.Fatalf("left of == should be +, got %s", add.Op)
	}
	mul := add.R.(*ast.BinaryExpr)
	if mul.Op != "*" {
		t.Fatalf("right of + should be *, got %s", mul.Op)
	}
}

func TestParseUnaryAndUpdate(t *testing.T) {
	e := exprOf(t, "-!x")
	u, ok := e.(*ast.UnaryExpr)
	if !ok || u.Op != "-" {
		t.Fatalf("got %#v", e)
	}
	inner, ok := u.X.(*ast.UnaryExpr)
	if !ok || inner.Op != "!" {
		t.Fatalf("inner %#v", u.X)
	}
	pre := exprOf(t, "++i")
	if up, ok := pre.(*ast.UpdateExpr); !ok || up.Postfix || up.Op != "++" {
		t.Fatalf("pre ++ got %#v", pre)
	}
	post := exprOf(t, "i--")
	if up, ok := post.(*ast.UpdateExpr); !ok || !up.Postfix || up.Op != "--" {
		t.Fatalf("post -- got %#v", post)
	}
}

func TestParseAssign(t *testing.T) {
	e := exprOf(t, "a.b += c + 1")
	as, ok := e.(*ast.AssignExpr)
	if !ok || as.Op != "+=" {
		t.Fatalf("got %#v", e)
	}
	me, ok := as.L.(*ast.MemberExpr)
	if !ok || me.Name != "b" {
		t.Fatalf("lhs = %#v", as.L)
	}
}

func TestParseTernaryAndNullCoalesce(t *testing.T) {
	e := exprOf(t, "a ?? b ? c : d")
	te, ok := e.(*ast.TernaryExpr)
	if !ok {
		t.Fatalf("want ternary root, got %T", e)
	}
	nc, ok := te.Cond.(*ast.BinaryExpr)
	if !ok || nc.Op != "??" {
		t.Fatalf("cond = %#v", te.Cond)
	}
	id, ok := nc.L.(*ast.Ident)
	if !ok || id.Name != "a" {
		t.Fatalf("nc.L = %#v", nc.L)
	}
	// 右侧结合：a ?? (b ?? c)
	right := exprOf(t, "a ?? b ?? c")
	rb := right.(*ast.BinaryExpr)
	if rb.Op != "??" {
		t.Fatalf("op = %s", rb.Op)
	}
	if inner, ok := rb.R.(*ast.BinaryExpr); !ok || inner.Op != "??" {
		t.Fatalf("?? should be right-associative, right = %#v", rb.R)
	}
}

func TestParseOptionalMemberAndArrow(t *testing.T) {
	e := exprOf(t, "a?.b?.c")
	outer, ok := e.(*ast.MemberExpr)
	if !ok || outer.Name != "c" || !outer.Optional {
		t.Fatalf("outer = %#v", e)
	}
	inner, ok := outer.X.(*ast.MemberExpr)
	if !ok || inner.Name != "b" || !inner.Optional {
		t.Fatalf("inner = %#v", outer.X)
	}
	arrow := exprOf(t, "p->value")
	am, ok := arrow.(*ast.MemberExpr)
	if !ok || !am.Arrow || am.Name != "value" {
		t.Fatalf("arrow = %#v", arrow)
	}
}

func TestParseRangesAndSpread(t *testing.T) {
	r := exprOf(t, "0..10")
	re, ok := r.(*ast.RangeExpr)
	if !ok || re.Inclusive || re.Start == nil || re.End == nil {
		t.Fatalf("range = %#v", r)
	}
	ri := exprOf(t, "1..=n")
	rie, ok := ri.(*ast.RangeExpr)
	if !ok || !rie.Inclusive {
		t.Fatalf("inclusive range = %#v", ri)
	}
	call := exprOf(t, "f(...args, x)")
	ce, ok := call.(*ast.CallExpr)
	if !ok || len(ce.Args) != 2 {
		t.Fatalf("call = %#v", call)
	}
	if !ce.Args[0].Spread {
		t.Fatalf("first arg should be spread")
	}
	// 初始化列表含 spread
	stmts := stmtsOf(t, "auto xs = [1, 2, 3];")
	vd := stmts[0].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	il, ok := vd.Init.(*ast.InitListExpr)
	if !ok || len(il.Elems) != 3 {
		t.Fatalf("init list = %#v", vd.Init)
	}
	spreadList := exprOf(t, "[...xs, 4]")
	sil, ok := spreadList.(*ast.InitListExpr)
	if !ok || !sil.Elems[0].Spread || len(sil.Elems) != 2 {
		t.Fatalf("spread list = %#v", spreadList)
	}
}

func TestParseBraceAndParenInitLists(t *testing.T) {
	e := exprOf(t, "Point{1, 2}")
	ce, ok := e.(*ast.CallExpr)
	if !ok || ce.Init == nil || len(ce.Init.Elems) != 2 {
		t.Fatalf("brace construct = %#v", e)
	}
	if ce.Init.Type == nil || ce.Init.Type.Name != "Point" {
		t.Fatalf("init type = %#v", ce.Init.Type)
	}
	vec := exprOf(t, "vector<i32>{1, 2, 3}")
	vc, ok := vec.(*ast.CallExpr)
	if !ok || vc.Init == nil || len(vc.Init.Elems) != 3 {
		t.Fatalf("vector init = %#v", vec)
	}
	if vc.Init.Type == nil || vc.Init.Type.Name != "vector" || len(vc.Init.Type.Args) != 1 {
		t.Fatalf("vector type = %#v", vc.Init.Type)
	}
}

func TestParseLambdas(t *testing.T) {
	// 值捕获 / 引用捕获 / this / 全部捕获
	cases := []struct {
		src  string
		want func(*ast.LambdaExpr) bool
	}{
		{"[x, &y, this](a, b) { return a + b; }", func(l *ast.LambdaExpr) bool {
			return len(l.Captures) == 3 && l.Captures[0].Name == "x" && !l.Captures[0].ByRef &&
				l.Captures[1].Name == "y" && l.Captures[1].ByRef && l.Captures[2].This
		}},
		{"[&](i32 a) -> i32 { return a; }", func(l *ast.LambdaExpr) bool {
			return len(l.Captures) == 1 && l.Captures[0].AllRef &&
				len(l.Params) == 1 && l.Params[0].Type != nil && l.Params[0].Type.Name == "i32" &&
				l.ReturnType != nil && l.ReturnType.Name == "i32"
		}},
		{"[=](a) { println(a); }", func(l *ast.LambdaExpr) bool {
			return len(l.Captures) == 1 && l.Captures[0].AllValue &&
				len(l.Params) == 1 && l.Params[0].Name == "a" && l.Params[0].Type == nil
		}},
		{"[](x, y) { return x * y; }", func(l *ast.LambdaExpr) bool {
			return len(l.Params) == 2 && l.Body != nil && len(l.Body.Stmts) == 1
		}},
	}
	for _, tc := range cases {
		e := exprOf(t, tc.src)
		lam, ok := e.(*ast.LambdaExpr)
		if !ok {
			t.Fatalf("for %q: got %T, want *ast.LambdaExpr", tc.src, e)
		}
		if !tc.want(lam) {
			t.Fatalf("for %q: unexpected lambda %+v", tc.src, lam)
		}
		if lam.Body == nil {
			t.Fatalf("for %q: missing body", tc.src)
		}
	}

	recv := exprOf(t, "<-ch")
	if _, ok := recv.(*ast.RecvExpr); !ok {
		t.Fatalf("recv = %#v", recv)
	}
}

func TestParseKeywordIntrinsics(t *testing.T) {
	no := exprOf(t, "nameof(x)")
	if n, ok := no.(*ast.NameOfExpr); !ok || n.X == nil {
		t.Fatalf("nameof = %#v", no)
	}
	rt := exprOf(t, "reflect(Type)")
	re, ok := rt.(*ast.ReflectExpr)
	if !ok || !re.IsType || re.Type == nil || re.Type.Name != "Type" {
		t.Fatalf("reflect(Type) = %#v", rt)
	}
	rv := exprOf(t, "reflect(x)")
	rev, ok := rv.(*ast.ReflectExpr)
	if !ok || rev.IsType || rev.X == nil {
		t.Fatalf("reflect(x) = %#v", rv)
	}
	cast := exprOf(t, "i32(x)")
	ce, ok := cast.(*ast.CallExpr)
	if !ok {
		t.Fatalf("i32(x) = %#v", cast)
	}
	if _, ok := ce.Fun.(*ast.TypeExprNode); !ok {
		t.Fatalf("cast fun = %T", ce.Fun)
	}
	bcast := exprOf(t, "buffer.alloc(4)")
	bm, ok := bcast.(*ast.CallExpr)
	if !ok {
		t.Fatalf("buffer alloc = %#v", bcast)
	}
	if _, ok := bm.Fun.(*ast.MemberExpr); !ok {
		t.Fatalf("buffer fun = %T", bm.Fun)
	}
	mk := exprOf(t, "make(chan<i32>, 2)")
	mc, ok := mk.(*ast.CallExpr)
	if !ok {
		t.Fatalf("make chan = %#v", mk)
	}
	if id, ok := mc.Fun.(*ast.Ident); !ok || id.Name != "make" {
		t.Fatalf("make fun = %#v", mc.Fun)
	}
}

func TestParseGenericCallsAndComparisons(t *testing.T) {
	ce := exprOf(t, "max<i32>(1, 2)")
	call, ok := ce.(*ast.CallExpr)
	if !ok || len(call.TypeArgs) != 1 || len(call.Args) != 2 {
		t.Fatalf("generic call = %#v", ce)
	}
	if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "max" {
		t.Fatalf("generic fun = %#v", call.Fun)
	}
	if call.TypeArgs[0].Name != "i32" {
		t.Fatalf("type arg = %s", call.TypeArgs[0].Name)
	}

	// `a < b` must remain a comparison.
	cmp := exprOf(t, "a < b")
	bin, ok := cmp.(*ast.BinaryExpr)
	if !ok || bin.Op != "<" {
		t.Fatalf("a < b parsed as %#v", cmp)
	}
	// 嵌套泛型 `Box<T>` 中的 `>>` 拆分
	box := exprOf(t, "Box<Box<i32>>{x}")
	bc, ok := box.(*ast.CallExpr)
	if !ok || bc.Init == nil || bc.Init.Type == nil {
		t.Fatalf("nested generic init = %#v", box)
	}
	if bc.Init.Type.Name != "Box" || len(bc.Init.Type.Args) != 1 || bc.Init.Type.Args[0].Name != "Box" {
		t.Fatalf("nested generic type = %#v", bc.Init.Type)
	}
	if len(bc.Init.Type.Args[0].Args) != 1 || bc.Init.Type.Args[0].Args[0].Name != "i32" {
		t.Fatalf("nested inner type = %#v", bc.Init.Type.Args[0])
	}
}

func TestParseMemberRefAndScope(t *testing.T) {
	mr := exprOf(t, "obj.*ref")
	if m, ok := mr.(*ast.MemberRefExpr); !ok || m.Ref == nil {
		t.Fatalf("member ref = %#v", mr)
	}
	sc := exprOf(t, "Color::Red")
	me, ok := sc.(*ast.MemberExpr)
	if !ok || !me.Scope || me.Name != "Red" {
		t.Fatalf("scope = %#v", sc)
	}
}

func TestParseTemplateLiteral(t *testing.T) {
	e := exprOf(t, "`hello ${name}, sum=${a + b}`")
	te, ok := e.(*ast.TemplateExpr)
	if !ok {
		t.Fatalf("got %T, want TemplateExpr", e)
	}
	// "hello " + name + ", sum=" + (a+b)
	if len(te.Parts) != 4 {
		t.Fatalf("parts = %d, want 4", len(te.Parts))
	}
	s0, ok := te.Parts[0].(*ast.StringLit)
	if !ok || s0.Value != "hello " {
		t.Fatalf("parts[0] = %#v", te.Parts[0])
	}
	if _, ok := te.Parts[1].(*ast.Ident); !ok {
		t.Fatalf("parts[1] = %#v", te.Parts[1])
	}
	if _, ok := te.Parts[3].(*ast.BinaryExpr); !ok {
		t.Fatalf("parts[3] = %#v", te.Parts[3])
	}
	plain := exprOf(t, "`plain`")
	pt, ok := plain.(*ast.TemplateExpr)
	if !ok || len(pt.Parts) != 1 {
		t.Fatalf("plain backtick = %#v", plain)
	}
	if ps, ok := pt.Parts[0].(*ast.StringLit); !ok || ps.Value != "plain" {
		t.Fatalf("plain backtick part = %#v", pt.Parts[0])
	}
}

// ---------------------------------------------------------------------------
// 函数声明
// ---------------------------------------------------------------------------

func TestParseFunctionDeclModifiers(t *testing.T) {
	f := parseSrc(t, `export i32 fetch(string url, i32 retries = 3, ...args) {
    return 1;
}
extern void log(string msg);
void log(string msg);
static i32 counter(i32 n) { return n; }
`)
	if len(f.Decls) != 4 {
		t.Fatalf("decls = %d, want 4", len(f.Decls))
	}
	fn := f.Decls[0].(*ast.FuncDecl)
	if fn.Name != "fetch" || !fn.Export {
		t.Fatalf("fn = %+v", fn)
	}
	if fn.ReturnType == nil || fn.ReturnType.Name != "i32" {
		t.Fatalf("return type = %#v", fn.ReturnType)
	}
	if len(fn.Params) != 3 {
		t.Fatalf("params = %d", len(fn.Params))
	}
	if fn.Params[0].Name != "url" || fn.Params[0].Type.Name != "string" {
		t.Fatalf("param0 = %+v", fn.Params[0])
	}
	if fn.Params[1].Default == nil {
		t.Fatalf("param1 should have default")
	}
	if !fn.Params[2].Variadic {
		t.Fatalf("param2 should be variadic")
	}
	ext := f.Decls[1].(*ast.FuncDecl)
	if !ext.Extern || !ext.Forward || ext.Body != nil {
		t.Fatalf("extern decl = %+v", ext)
	}
	ov := f.Decls[2].(*ast.FuncDecl)
	if ov.Name != "log" || !ov.Forward || ov.Body != nil {
		t.Fatalf("forward decl = %+v", ov)
	}
	st := f.Decls[3].(*ast.FuncDecl)
	if !st.Static || st.Name != "counter" {
		t.Fatalf("static decl = %+v", st)
	}
}

func TestParseOperatorOverloads(t *testing.T) {
	f := parseSrc(t, `Vec2 operator+(Vec2 a, Vec2 b) { return a; }
`)
	fd := f.Decls[0].(*ast.FuncDecl)
	if fd.Operator != "+" || fd.Name != "operator+" {
		t.Fatalf("operator decl = %+v", fd)
	}
}

func TestParseGenericFunctionAndWhere(t *testing.T) {
	f := parseSrc(t, `T max<T>(T a, T b) where T: Comparable + Equatable {
    return a;
}
`)
	fd := f.Decls[0].(*ast.FuncDecl)
	if len(fd.TypeParams) != 1 || fd.TypeParams[0].Name != "T" {
		t.Fatalf("type params = %+v", fd.TypeParams)
	}
	cs := fd.Where["T"]
	if len(cs) != 2 || cs[0] != "Comparable" || cs[1] != "Equatable" {
		t.Fatalf("where = %+v", fd.Where)
	}
}

func TestParseTypeParameterBoundsInline(t *testing.T) {
	f := parseSrc(t, `T echo<T: Comparable>(T x) { return x; }
`)
	fd := f.Decls[0].(*ast.FuncDecl)
	if len(fd.TypeParams) != 1 || len(fd.TypeParams[0].Constraints) != 1 || fd.TypeParams[0].Constraints[0] != "Comparable" {
		t.Fatalf("inline bound = %+v", fd.TypeParams)
	}
}

// ---------------------------------------------------------------------------
// 变量声明（auto、const、解构）
// ---------------------------------------------------------------------------

func TestParseVarDecls(t *testing.T) {
	stmts := stmtsOf(t, `
auto a = 1;
auto b: i64 = 2;
auto c: i32;
auto d = 42;
const i32 e = 10;
i32 f = 1 + 2;
vector<i32> g = {1, 2, 3};
Point h{1, 2};
`)
	if len(stmts) != 8 {
		t.Fatalf("stmts = %d, want 8", len(stmts))
	}
	a := stmts[0].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if !a.Auto || a.Name != "a" || a.Init == nil {
		t.Fatalf("a = %+v", a)
	}
	b := stmts[1].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if b.Type == nil || b.Type.Name != "i64" {
		t.Fatalf("b = %+v", b)
	}
	c := stmts[2].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if !c.Auto || c.Init != nil || c.Type == nil || c.Type.Name != "i32" {
		t.Fatalf("c = %+v", c)
	}
	short := stmts[3].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if !short.Auto || short.Name != "d" || short.Init == nil || short.Short {
		t.Fatalf("short = %+v", short)
	}
	d := stmts[4].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if !d.Const || d.Type == nil || d.Type.Name != "i32" {
		t.Fatalf("d = %+v", d)
	}
	e := stmts[5].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if e.Type == nil || e.Type.Name != "i32" || e.Init == nil {
		t.Fatalf("e = %+v", e)
	}
	vec := stmts[6].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if vec.Type == nil || vec.Type.Name != "vector" || len(vec.Type.Args) != 1 {
		t.Fatalf("vec = %+v", vec)
	}
	if _, ok := vec.Init.(*ast.InitListExpr); !ok {
		t.Fatalf("vec init = %T", vec.Init)
	}
	pt := stmts[7].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if pt.Type == nil || pt.Type.Name != "Point" {
		t.Fatalf("pt = %+v", pt)
	}
	if _, ok := pt.Init.(*ast.InitListExpr); !ok {
		t.Fatalf("pt init = %T", pt.Init)
	}
}

func TestParseColonEqualsDisallowed(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "statement",
			src:  `void main() { x := 1; }`,
			want: "':=' is not supported; use 'auto x = ...'",
		},
		{
			name: "for_init",
			src:  `void main() { for (i := 0; i < 3; i++) {} }`,
			want: "':=' is not supported; use 'auto i = ...'",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			list := &diag.List{}
			f := Parse("colon_eq.xmcpp", tc.src, list)
			if f == nil {
				t.Fatalf("parse returned nil")
			}
			found := false
			for _, d := range list.Items {
				if d.Severity == diag.Error && strings.Contains(d.Message, tc.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing diagnostic %q; got:\n%s", tc.want, list.String())
			}
		})
	}
}

func TestParseDestructure(t *testing.T) {
	stmts := stmtsOf(t, `
auto [a, b] = pair();
auto {x, y} = obj;
auto {x: ax, y: ay} = obj;
`)
	if len(stmts) != 3 {
		t.Fatalf("stmts = %d", len(stmts))
	}
	d0, ok := stmts[0].(*ast.DestructureStmt)
	if !ok || d0.Object || len(d0.Names) != 2 || d0.Names[0] != "a" || d0.Names[1] != "b" {
		t.Fatalf("d0 = %#v", stmts[0])
	}
	if _, ok := d0.Value.(*ast.CallExpr); !ok {
		t.Fatalf("d0 value = %T", d0.Value)
	}
	d1, ok := stmts[1].(*ast.DestructureStmt)
	if !ok || !d1.Object || len(d1.Names) != 2 || len(d1.Fields) != 2 {
		t.Fatalf("d1 = %#v", stmts[1])
	}
	if d1.Names[0] != "x" || d1.Fields[0] != "x" {
		t.Fatalf("d1 names/fields = %+v / %+v", d1.Names, d1.Fields)
	}
	d2, ok := stmts[2].(*ast.DestructureStmt)
	if !ok || d2.Names[0] != "ax" || d2.Fields[0] != "x" || d2.Names[1] != "ay" || d2.Fields[1] != "y" {
		t.Fatalf("d2 = %#v", stmts[2])
	}
}

// ---------------------------------------------------------------------------
// 语句
// ---------------------------------------------------------------------------

func TestParseIfElse(t *testing.T) {
	stmts := stmtsOf(t, `
if (a > 0) {
    x = 1;
} else if (a < 0) {
    x = -1;
} else {
    x = 0;
}
`)
	ifs, ok := stmts[0].(*ast.IfStmt)
	if !ok {
		t.Fatalf("stmts[0] = %T", stmts[0])
	}
	if !ifs.HasElse || ifs.Else == nil {
		t.Fatalf("if hasElse = %v", ifs.HasElse)
	}
	elseIf, ok := ifs.Else.(*ast.IfStmt)
	if !ok {
		t.Fatalf("else branch = %T", ifs.Else)
	}
	if !elseIf.HasElse {
		t.Fatalf("else-if should have else")
	}
	if _, ok := elseIf.Else.(*ast.BlockStmt); !ok {
		t.Fatalf("final else = %T", elseIf.Else)
	}
}

func TestParseIfInitDecl(t *testing.T) {
	stmts := stmtsOf(t, `
auto n = get();
if (auto m = get()) {
    use(m);
}
if (i32 k = get()) {
    use(k);
}
`)
	if len(stmts) != 3 {
		t.Fatalf("stmts = %d", len(stmts))
	}
	ifs := stmts[1].(*ast.IfStmt)
	if ifs.Init == nil || !ifs.Init.Auto || ifs.Init.Name != "m" {
		t.Fatalf("auto if init = %#v", ifs.Init)
	}
	if ifs.Cond == nil {
		t.Fatalf("missing cond")
	}
	typed := stmts[2].(*ast.IfStmt)
	if typed.Init == nil || typed.Init.Type == nil || typed.Init.Type.Name != "i32" {
		t.Fatalf("typed if init = %#v", typed.Init)
	}
}

func TestParseLoops(t *testing.T) {
	stmts := stmtsOf(t, `
while (i < 10) {
    i++;
}
do {
    i--;
} while (i > 0);
for (int i = 0; i < 10; i++) {
    continue;
}
for (auto i = 0; i < n; i += 2) {
    break;
}
for (auto x : xs) {
    println(x);
}
for (int x : xs) {
    println(x);
}
for (auto [k, v] : m) {
    println(k);
}
`)
	if len(stmts) != 7 {
		t.Fatalf("stmts = %d, want 7", len(stmts))
	}
	if _, ok := stmts[0].(*ast.WhileStmt); !ok {
		t.Fatalf("0 = %T", stmts[0])
	}
	dw, ok := stmts[1].(*ast.DoWhileStmt)
	if !ok || dw.Body == nil || dw.Cond == nil {
		t.Fatalf("1 = %#v", stmts[1])
	}
	fs, ok := stmts[2].(*ast.ForStmt)
	if !ok || fs.Init == nil || fs.Cond == nil || fs.Step == nil || fs.Body == nil {
		t.Fatalf("2 = %#v", stmts[2])
	}
	decl := fs.Init.(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if decl.Name != "i" || decl.Type == nil || decl.Type.Name != "int" {
		t.Fatalf("for init = %+v", decl)
	}
	// body should have continue stmt
	cont := fs.Body.(*ast.BlockStmt).Stmts[0]
	if _, ok := cont.(*ast.ContinueStmt); !ok {
		t.Fatalf("for body = %T", cont)
	}
	fs2 := stmts[3].(*ast.ForStmt)
	if fs2.Init == nil {
		t.Fatalf("for(auto i=0): no init")
	}
	fs2Decl, ok := fs2.Init.(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if !ok || !fs2Decl.Auto || fs2Decl.Name != "i" {
		t.Fatalf("for(auto i=0) init = %T", fs2.Init)
	}
	brk := fs2.Body.(*ast.BlockStmt).Stmts[0]
	if _, ok := brk.(*ast.BreakStmt); !ok {
		t.Fatalf("for(auto i=0) body = %T", brk)
	}

	rf, ok := stmts[4].(*ast.RangeForStmt)
	if !ok || rf.Decl == nil || !rf.Decl.Auto || rf.Decl.Name != "x" {
		t.Fatalf("range for auto = %#v", stmts[4])
	}
	if _, ok := rf.Iterable.(*ast.Ident); !ok {
		t.Fatalf("iterable = %T", rf.Iterable)
	}
	rf2, ok := stmts[5].(*ast.RangeForStmt)
	if !ok || rf2.Decl.Type == nil || rf2.Decl.Type.Name != "int" {
		t.Fatalf("range for typed = %#v", stmts[5])
	}
	rf3, ok := stmts[6].(*ast.RangeForStmt)
	if !ok || len(rf3.Names) != 2 || rf3.Names[0] != "k" || rf3.Names[1] != "v" {
		t.Fatalf("range for map = %#v", stmts[6])
	}
}

func TestParseSwitch(t *testing.T) {
	stmts := stmtsOf(t, `
switch (color) {
case Color::Red, Color::Green:
    println("warm");
    break;
case Color::Blue:
    break;
default:
    println("other");
}
`)
	sw, ok := stmts[0].(*ast.SwitchStmt)
	if !ok {
		t.Fatalf("stmts[0] = %T", stmts[0])
	}
	if sw.Expr == nil {
		t.Fatalf("switch expr nil")
	}
	if len(sw.Cases) != 3 {
		t.Fatalf("cases = %d", len(sw.Cases))
	}
	c0 := sw.Cases[0]
	if len(c0.Exprs) != 2 || c0.Default {
		t.Fatalf("case0 = %+v", c0)
	}
	if len(c0.Body) != 2 {
		t.Fatalf("case0 body = %d", len(c0.Body))
	}
	if _, ok := c0.Body[1].(*ast.BreakStmt); !ok {
		t.Fatalf("case0 break = %T", c0.Body[1])
	}
	if !sw.Cases[2].Default {
		t.Fatalf("case2 should be default")
	}
}

func TestParseSwitchWithInitDecl(t *testing.T) {
	stmts := stmtsOf(t, `
switch (i32 x = get()) {
case 1:
    break;
}
`)
	sw := stmts[0].(*ast.SwitchStmt)
	if sw.Init == nil || sw.Init.Name != "x" || sw.Expr == nil {
		t.Fatalf("switch init = %#v, expr = %#v", sw.Init, sw.Expr)
	}
}

func TestParseJumpStatements(t *testing.T) {
	stmts := stmtsOf(t, `
break outer;
continue;
out;
out outer;
out.write("x");
return;
return 42;
return [a, b];
`)
	if len(stmts) != 8 {
		t.Fatalf("stmts = %d, want 8", len(stmts))
	}
	b := stmts[0].(*ast.BreakStmt)
	if b.Label != "outer" {
		t.Fatalf("break label = %q", b.Label)
	}
	if _, ok := stmts[1].(*ast.ContinueStmt); !ok {
		t.Fatalf("stmt1 = %T", stmts[1])
	}
	o := stmts[2].(*ast.OutStmt)
	if o.Label != "" {
		t.Fatalf("out label = %q", o.Label)
	}
	ol := stmts[3].(*ast.OutStmt)
	if ol.Label != "outer" {
		t.Fatalf("out label = %q", ol.Label)
	}
	// `out` 作为普通标识符表达式
	es, ok := stmts[4].(*ast.ExprStmt)
	if !ok {
		t.Fatalf("stmt4 = %T", stmts[4])
	}
	if _, ok := es.X.(*ast.CallExpr); !ok {
		t.Fatalf("out.write call = %T", es.X)
	}
	r0 := stmts[5].(*ast.ReturnStmt)
	if r0.Value != nil || len(r0.Multi) != 0 {
		t.Fatalf("r0 = %+v", r0)
	}
	r1 := stmts[6].(*ast.ReturnStmt)
	if _, ok := r1.Value.(*ast.IntLit); !ok {
		t.Fatalf("r1 = %#v", r1)
	}
	r2 := stmts[7].(*ast.ReturnStmt)
	if len(r2.Multi) != 2 {
		t.Fatalf("multi return = %+v", r2)
	}
}

func TestParseLabeledBlock(t *testing.T) {
	stmts := stmtsOf(t, `
outer: {
    break outer;
}
`)
	ls, ok := stmts[0].(*ast.LabeledStmt)
	if !ok || ls.Label != "outer" {
		t.Fatalf("labeled = %#v", stmts[0])
	}
	blk, ok := ls.Stmt.(*ast.BlockStmt)
	if !ok || blk.Label != "outer" {
		t.Fatalf("block label = %#v", ls.Stmt)
	}
}

func TestParseDeferTryCatchThrowYield(t *testing.T) {
	stmts := stmtsOf(t, `
defer close(file);
try {
    risky();
} catch (FileError e) {
    log(e);
} catch (...) {
    rethrow();
} finally {
    cleanup();
}
throw Error("boom");
throw;
go work();
`)
	if len(stmts) != 5 {
		t.Fatalf("stmts = %d, want 5", len(stmts))
	}
	def := stmts[0].(*ast.DeferStmt)
	if def.X == nil {
		t.Fatalf("defer x nil")
	}
	try, ok := stmts[1].(*ast.TryStmt)
	if !ok {
		t.Fatalf("stmt1 = %T", stmts[1])
	}
	if try.Body == nil || len(try.Catches) != 2 || try.Finally == nil {
		t.Fatalf("try = %+v", try)
	}
	if try.Catches[0].Type == nil || try.Catches[0].Type.Name != "FileError" || try.Catches[0].Name != "e" {
		t.Fatalf("catch0 = %+v", try.Catches[0])
	}
	if !try.Catches[1].All {
		t.Fatalf("catch1 should be catch-all")
	}
	th := stmts[2].(*ast.ThrowStmt)
	if th.X == nil {
		t.Fatalf("throw x nil")
	}
	reth := stmts[3].(*ast.ThrowStmt)
	if reth.X != nil {
		t.Fatalf("rethrow should have nil expr, got %#v", reth.X)
	}
	if _, ok := stmts[4].(*ast.GoStmt); !ok {
		t.Fatalf("stmt4 = %T", stmts[4])
	}
}

func TestParseTryFinallyOnly(t *testing.T) {
	stmts := stmtsOf(t, `try { a(); } finally { b(); }`)
	try := stmts[0].(*ast.TryStmt)
	if len(try.Catches) != 0 || try.Finally == nil {
		t.Fatalf("try = %+v", try)
	}
}

// ---------------------------------------------------------------------------
// 声明：struct / class / interface / enum / 类型别名
// ---------------------------------------------------------------------------

func TestParseStructWithTagsAndDecorators(t *testing.T) {
	f := parseSrc(t, `@json
struct User {
    i32 id;
    string name;
    string email `+"`"+`json:"email" validate:"required"`+"`"+`;
}
`)
	cd, ok := f.Decls[0].(*ast.ClassDecl)
	if !ok || cd.Kind != "struct" || cd.Name != "User" {
		t.Fatalf("struct = %#v", f.Decls[0])
	}
	if len(cd.Decorators) != 1 || cd.Decorators[0].Name != "json" {
		t.Fatalf("decorators = %+v", cd.Decorators)
	}
	if len(cd.Fields) != 3 {
		t.Fatalf("fields = %d", len(cd.Fields))
	}
	if cd.Fields[0].Name != "id" || cd.Fields[0].Type.Name != "i32" || cd.Fields[0].Access != "public" {
		t.Fatalf("field0 = %+v", cd.Fields[0])
	}
	tags := cd.Fields[2].Tags
	if len(tags) != 2 || tags["json"] != "email" || tags["validate"] != "required" {
		t.Fatalf("tags = %+v", tags)
	}
}

func TestParseStructRejectsAccessLabels(t *testing.T) {
	list := &diag.List{}
	_ = Parse("test.xmcpp", `struct Point {
public:
    f64 x;
    f64 y;
};
`, list)
	if !list.HasErrors() {
		t.Fatal("expected parse error for struct access labels")
	}
	found := false
	for _, d := range list.Items {
		if strings.Contains(d.Message, "cannot use access labels") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing access-label diagnostic: %+v", list.Items)
	}
}

func TestParseClassMembersAccessControl(t *testing.T) {
	f := parseSrc(t, `class Counter : Base impl: Printable, Comparable {
private:
    i32 value;
protected:
    string label = "c";
public:
    Counter(i32 v) : Base(v), value(v) {
        this.value = v;
    }
    ~Counter() {
        cleanup();
    }
    i32 get() const {
        return value;
    }
    virtual void reset() {
        value = 0;
    }
    override string toString() {
        return "c";
    }
    static Counter create() {
        return Counter(0);
    }
    final void seal() {}
    i32 operator+(Counter other) {
        return value + other.value;
    }
    i32 operator[](i32 i) {
        return i;
    }
}
`)
	cd, ok := f.Decls[0].(*ast.ClassDecl)
	if !ok || cd.Kind != "class" || cd.Name != "Counter" {
		t.Fatalf("class = %#v", f.Decls[0])
	}
	if cd.BaseClass == nil || cd.BaseClass.Name != "Base" {
		t.Fatalf("base = %#v", cd.BaseClass)
	}
	if len(cd.Interfaces) != 2 || cd.Interfaces[0].Name != "Printable" || cd.Interfaces[1].Name != "Comparable" {
		t.Fatalf("interfaces = %+v", cd.Interfaces)
	}
	if len(cd.Fields) != 2 {
		t.Fatalf("fields = %d", len(cd.Fields))
	}
	if cd.Fields[0].Access != "private" || cd.Fields[1].Access != "protected" {
		t.Fatalf("field access = %q, %q", cd.Fields[0].Access, cd.Fields[1].Access)
	}
	if cd.Fields[1].Init == nil {
		t.Fatalf("field init missing")
	}
	if len(cd.Constructors) != 1 {
		t.Fatalf("constructors = %d", len(cd.Constructors))
	}
	ctor := cd.Constructors[0]
	if !ctor.IsCtor || ctor.Access != "public" || len(ctor.InitList) != 2 {
		t.Fatalf("ctor = %+v", ctor)
	}
	if ctor.InitList[0].Name != "Base" || ctor.InitList[1].Name != "value" {
		t.Fatalf("init list = %+v", ctor.InitList)
	}
	if cd.Destructor == nil || !cd.Destructor.IsDtor || cd.Destructor.DestructorNm != "~Counter" {
		t.Fatalf("dtor = %+v", cd.Destructor)
	}
	if len(cd.Methods) != 7 {
		t.Fatalf("methods = %d: %+v", len(cd.Methods), methodNames(cd.Methods))
	}
	get := cd.Methods[0]
	if get.Name != "get" || !get.ConstMethod || get.ReturnType == nil || get.ReturnType.Name != "i32" {
		t.Fatalf("get = %+v", get)
	}
	reset := cd.Methods[1]
	if !reset.Virtual || reset.ReturnType == nil || reset.ReturnType.Name != "void" {
		t.Fatalf("reset = %+v", reset)
	}
	toString := cd.Methods[2]
	if !toString.Override {
		t.Fatalf("toString = %+v", toString)
	}
	create := cd.Methods[3]
	if !create.Static || create.ReturnType.Name != "Counter" {
		t.Fatalf("create = %+v", create)
	}
	seal := cd.Methods[4]
	if !seal.Final {
		t.Fatalf("seal = %+v", seal)
	}
	op := cd.Methods[5]
	if op.Operator != "+" {
		t.Fatalf("operator = %q", op.Operator)
	}
	idx := cd.Methods[6]
	if idx.Operator != "[]" {
		t.Fatalf("operator = %q", idx.Operator)
	}
}

func methodNames(ms []*ast.FuncDecl) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		if m.Operator != "" {
			out = append(out, "operator"+m.Operator)
		} else {
			out = append(out, m.Name)
		}
	}
	return out
}

func TestParseInterfaceAndGenericClass(t *testing.T) {
	f := parseSrc(t, `interface Printable {
    string toString();
}
class Box<T> where T: Comparable {
    T value;
    T get() { return value; }
}
`)
	iface := f.Decls[0].(*ast.ClassDecl)
	if iface.Kind != "interface" || len(iface.Methods) != 1 || iface.Methods[0].Name != "toString" {
		t.Fatalf("interface = %+v", iface)
	}
	if iface.Methods[0].Forward != true || iface.Methods[0].Body != nil {
		t.Fatalf("interface method should be forward decl: %+v", iface.Methods[0])
	}
	box := f.Decls[1].(*ast.ClassDecl)
	if box.Kind != "class" || len(box.TypeParams) != 1 || box.TypeParams[0].Name != "T" {
		t.Fatalf("box = %+v", box)
	}
	if cs := box.Where["T"]; len(cs) != 1 || cs[0] != "Comparable" {
		t.Fatalf("box where = %+v", box.Where)
	}
}

func TestParseEnumDecl(t *testing.T) {
	f := parseSrc(t, `enum Color : i32 {
    Red = 1,
    Green,
    Blue = 4
}
`)
	ed, ok := f.Decls[0].(*ast.EnumDecl)
	if !ok || ed.Name != "Color" {
		t.Fatalf("enum = %#v", f.Decls[0])
	}
	if ed.Underlying == nil || ed.Underlying.Name != "i32" {
		t.Fatalf("underlying = %#v", ed.Underlying)
	}
	if len(ed.Members) != 3 {
		t.Fatalf("members = %d", len(ed.Members))
	}
	if ed.Members[0].Value == nil {
		t.Fatalf("Red should have value")
	}
	if ed.Members[1].Value != nil {
		t.Fatalf("Green should not have value")
	}
	if ed.Members[2].Name != "Blue" || ed.Members[2].Value == nil {
		t.Fatalf("Blue = %+v", ed.Members[2])
	}
}

func TestParseTypeAlias(t *testing.T) {
	f := parseSrc(t, `type UserId = i64;
export type Callback = (i32) -> void;
`)
	ta := f.Decls[0].(*ast.TypeAliasDecl)
	if ta.Name != "UserId" || ta.Target.Name != "i64" {
		t.Fatalf("alias0 = %+v", ta)
	}
	ta2 := f.Decls[1].(*ast.TypeAliasDecl)
	if ta2.Name != "Callback" || ta2.Target.Kind != ast.TypeFunc || len(ta2.Target.ParamTypes) != 1 {
		t.Fatalf("alias1 = %+v", ta2)
	}
	if ta2.Target.Result == nil || ta2.Target.Result.Name != "void" {
		t.Fatalf("alias1 result = %#v", ta2.Target.Result)
	}
}

func TestParseDecoratorWithArgs(t *testing.T) {
	f := parseSrc(t, `@route("/users", "GET")
void listUsers() {}
`)
	fd := f.Decls[0].(*ast.FuncDecl)
	if len(fd.Decorators) != 1 || fd.Decorators[0].Name != "route" || len(fd.Decorators[0].Args) != 2 {
		t.Fatalf("decorators = %+v", fd.Decorators)
	}
}

// ---------------------------------------------------------------------------
// 类型语法
// ---------------------------------------------------------------------------

func TestParseTypeForms(t *testing.T) {
	f := parseSrc(t, `void main() {
    array<i32, 4> a;
    vector<i32> v;
    map<string, vector<i32>> m;
    optional<string> o;
    Node* p;
    array<i32, 4> a2 = {1, 2, 3, 4};
    vector<i32> v2{1, 2, 3};
    auto x = nil;
}
[i32, string] pairOf(i32 a) { return [a, "x"]; }
(i32, bool) -> string formatter;
`)
	stmts := f.Decls[0].(*ast.FuncDecl).Body.Stmts
	if len(stmts) != 8 {
		t.Fatalf("stmts = %d", len(stmts))
	}
	arr := stmts[0].(*ast.DeclStmt).Decl.(*ast.VarDecl).Type
	if arr == nil || arr.Name != "array" || len(arr.Args) != 2 || arr.Args[1].Name != "4" {
		t.Fatalf("array type = %#v", arr)
	}
	vec := stmts[1].(*ast.DeclStmt).Decl.(*ast.VarDecl).Type
	if vec == nil || vec.Name != "vector" || len(vec.Args) != 1 {
		t.Fatalf("vector type = %#v", vec)
	}
	m := stmts[2].(*ast.DeclStmt).Decl.(*ast.VarDecl).Type
	if m == nil || m.Name != "map" || len(m.Args) != 2 || m.Args[1].Name != "vector" {
		t.Fatalf("map type = %#v", m)
	}
	opt := stmts[3].(*ast.DeclStmt).Decl.(*ast.VarDecl).Type
	if opt == nil || opt.Name != "optional" || len(opt.Args) != 1 {
		t.Fatalf("optional type = %#v", opt)
	}
	ptr := stmts[4].(*ast.DeclStmt).Decl.(*ast.VarDecl).Type
	if ptr == nil || ptr.Kind != ast.TypePointer || ptr.Elem == nil || ptr.Elem.Name != "Node" {
		t.Fatalf("ptr type = %#v", ptr)
	}
	arr2 := stmts[5].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if arr2.Init == nil {
		t.Fatalf("arr2 init nil")
	}
	if _, ok := arr2.Init.(*ast.InitListExpr); !ok {
		t.Fatalf("arr2 init = %T", arr2.Init)
	}
	vec2 := stmts[6].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if vec2.Init == nil {
		t.Fatalf("vec2 init nil")
	}
	if _, ok := vec2.Init.(*ast.InitListExpr); !ok {
		t.Fatalf("vec2 init = %T", vec2.Init)
	}
	// 多返回值类型与函数类型
	pairFn := f.Decls[1].(*ast.FuncDecl)
	if pairFn.ReturnType == nil || pairFn.ReturnType.Kind != ast.TypeTuple {
		t.Fatalf("multi-return type = %#v", pairFn.ReturnType)
	}
	if len(pairFn.ReturnType.Args) != 2 || pairFn.ReturnType.Args[0].Name != "i32" || pairFn.ReturnType.Args[1].Name != "string" {
		t.Fatalf("multi-return args = %#v", pairFn.ReturnType.Args)
	}
	fmtDecl := f.Decls[2].(*ast.VarDecl)
	if fmtDecl.Name != "formatter" || fmtDecl.Type == nil || fmtDecl.Type.Kind != ast.TypeFunc {
		t.Fatalf("func type = %#v", fmtDecl)
	}
	fmtType := fmtDecl.Type
	if len(fmtType.ParamTypes) != 2 || fmtType.Result == nil || fmtType.Result.Name != "string" {
		t.Fatalf("func type params = %#v", fmtType)
	}
}

func TestParseAliasNamedTypeQualified(t *testing.T) {
	f := parseSrc(t, `std.io.File f;
mod.Type x;
`)
	v0 := f.Decls[0].(*ast.VarDecl)
	if v0.Type.Name != "std.io.File" {
		t.Fatalf("qualified type = %q", v0.Type.Name)
	}
	v1 := f.Decls[1].(*ast.VarDecl)
	if v1.Type.Name != "mod.Type" {
		t.Fatalf("qualified type = %q", v1.Type.Name)
	}
}

// ---------------------------------------------------------------------------
// 上下文关键字与边界情况
// ---------------------------------------------------------------------------

func TestParseContextualKeywordsAsIdentifiers(t *testing.T) {
	// `out` 在 stdlib 中常作为变量名使用。
	stmts := stmtsOf(t, `
auto out = getWriter();
out.write("hello");
`)
	if len(stmts) != 2 {
		t.Fatalf("stmts = %d", len(stmts))
	}
	vd := stmts[0].(*ast.DeclStmt).Decl.(*ast.VarDecl)
	if vd.Name != "out" {
		t.Fatalf("var name = %q", vd.Name)
	}
}

func TestParseMemberNamedLikeKeyword(t *testing.T) {
	for _, expr := range []string{"x.type()", "m.map()", "e.error()", "o.optional"} {
		e := exprOf(t, expr)
		if _, ok := e.(*ast.CallExpr); !ok {
			if _, ok := e.(*ast.MemberExpr); !ok {
				t.Fatalf("%q parsed as %T", expr, e)
			}
		}
	}
}

func TestParseEmptyAndErrorRecovery(t *testing.T) {
	list := &diag.List{}
	// 空文件不应 panic
	f := Parse("empty.xmcpp", "", list)
	if f == nil || len(f.Decls) != 0 {
		t.Fatalf("empty file = %#v", f)
	}
	// 语法错误应产生诊断而不是 panic / 死循环
	list = &diag.List{}
	bad := Parse("bad.xmcpp", `void main( { println(; }`, list)
	if bad == nil {
		t.Fatalf("bad file nil")
	}
	if !list.HasErrors() {
		t.Fatalf("expected diagnostics for malformed input, got none")
	}
}

// ---------------------------------------------------------------------------
// AST Walk 覆盖
// ---------------------------------------------------------------------------

func TestAstWalkVisitsAllNodes(t *testing.T) {
	src := `import lib;
@dec
struct S {
    i32 field;
    i32 method(i32 x) { return x; }
    S() : field(0) {}
    ~S() {}
}
enum E { A = 1, B }
type Alias = i32;
i32 g(i32 a, ...rest) {
    auto x = 1;
    const i32 y = 2;
    auto [p, q] = pair();
    auto {u, v} = obj;
    if (x > 0) {
        x = x + 1;
    } else {
        x = -x;
    }
    while (x < 10) { x++; }
    do { x--; } while (x > 0);
    for (i32 i = 0; i < 1; i++) { break; }
    for (auto it : list) { continue; }
    switch (x) {
    case 1: break;
    default: break;
    }
    label: {
        break label;
    }
    try {
        throw Error("x");
    } catch (Error e) {
        out;
    } finally {
        defer cleanup();
    }
    return [1, 2];
}
`
	f := parseSrc(t, src)
	count := 0
	ast.Walk(f, func(n ast.Node) bool {
		count++
		return true
	})
	if count < 40 {
		t.Fatalf("Walk visited only %d nodes", count)
	}
}

// ---------------------------------------------------------------------------
// 错误输入测试（期望产生诊断且不崩溃）
// ---------------------------------------------------------------------------

func TestParseErrorsProduceDiagnostics(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"missing semi", `void main() { auto x = 1 }`},
		{"missing rparen", `void main() { foo(1, 2; }`},
		{"bad expr", `void main() { auto x = ; }`},
		{"unterminated block", `void main() { if (a) {`},
		{"missing body", `void main() { try { a(); } }`},
		{"bad decl", `struct {}`},
		{"duplicate module", `module a; module b; void main() {}`},
		{"bad lambda", `void main() { auto f = [x] -> i32; }`},
		{"missing switch clause", `void main() { switch (x) { foo(); } }`},
		{"bad destructure", `void main() { auto [] = x; }`},
		{"bad generic decl", `Box<i32 x;`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			list := &diag.List{}
			f := Parse("err.xmcpp", tc.src, list)
			if f == nil && list.HasErrors() {
				// 允许返回 nil 但必须有诊断
				return
			}
			if !list.HasErrors() {
				t.Fatalf("expected parse errors for %q, got none (file=%+v)", tc.src, f)
			}
		})
	}
}

// 确认 parser 使用 Lex 和 parser.New 的路径一致。
func TestNewWithTokens(t *testing.T) {
	list := &diag.List{}
	toks := lexer.Lex("t.xmcpp", "i32 x = 1;", list)
	p := New("t.xmcpp", toks, list)
	f := p.ParseFile()
	if list.HasErrors() {
		t.Fatalf("unexpected errors: %+v", list.Items)
	}
	if len(f.Decls) != 1 {
		t.Fatalf("decls = %d", len(f.Decls))
	}
	vd := f.Decls[0].(*ast.VarDecl)
	if vd.Name != "x" || vd.Type.Name != "i32" {
		t.Fatalf("var = %+v", vd)
	}
}

// ---------------------------------------------------------------------------
// 补充边界用例
// ---------------------------------------------------------------------------

func TestParseBitwiseAndShiftPrecedence(t *testing.T) {
	// a | b ^ c & d << 1 + 2
	e := exprOf(t, "a | b ^ c & d << 1 + 2")
	or, ok := e.(*ast.BinaryExpr)
	if !ok || or.Op != "|" {
		t.Fatalf("root = %#v", e)
	}
	xor, ok := or.R.(*ast.BinaryExpr)
	if !ok || xor.Op != "^" {
		t.Fatalf("or.R = %#v", or.R)
	}
	and, ok := xor.R.(*ast.BinaryExpr)
	if !ok || and.Op != "&" {
		t.Fatalf("xor.R = %#v", xor.R)
	}
	shl, ok := and.R.(*ast.BinaryExpr)
	if !ok || shl.Op != "<<" {
		t.Fatalf("and.R = %#v", and.R)
	}
	add, ok := shl.R.(*ast.BinaryExpr)
	if !ok || add.Op != "+" {
		t.Fatalf("shl.R = %#v", shl.R)
	}
	// 移位、位运算符全量
	for _, op := range []string{"&", "|", "^", "<<", ">>"} {
		e := exprOf(t, "x "+op+" 1")
		if b, ok := e.(*ast.BinaryExpr); !ok || b.Op != op {
			t.Fatalf("operator %s = %#v", op, e)
		}
	}
}

func TestParseAssignmentOperators(t *testing.T) {
	ops := []string{"=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>="}
	for _, op := range ops {
		e := exprOf(t, "x "+op+" 1")
		as, ok := e.(*ast.AssignExpr)
		if !ok || as.Op != op {
			t.Fatalf("assignment %s parsed as %#v", op, e)
		}
	}
	// 链式赋值右结合：a = b = c
	e := exprOf(t, "a = b = c")
	as := e.(*ast.AssignExpr)
	inner, ok := as.R.(*ast.AssignExpr)
	if !ok || inner.Op != "=" {
		t.Fatalf("chained assignment = %#v", as.R)
	}
}

func TestParseArrayGenericTypeArg(t *testing.T) {
	// 含数字泛型参数 array<i32, 4> 用于表达式中的构造
	e := exprOf(t, "array<i32, 4>{1, 2, 3, 4}")
	ce, ok := e.(*ast.CallExpr)
	if !ok || ce.Init == nil || ce.Init.Type == nil {
		t.Fatalf("array construct = %#v", e)
	}
	if ce.Init.Type.Name != "array" || len(ce.Init.Type.Args) != 2 || ce.Init.Type.Args[1].Name != "4" {
		t.Fatalf("array type = %#v", ce.Init.Type)
	}
	if len(ce.Init.Elems) != 4 {
		t.Fatalf("array elems = %d", len(ce.Init.Elems))
	}
}

func TestParseTemplateEscapes(t *testing.T) {
	e := exprOf(t, "`a\\n${x}\\${literal}\\``")
	te, ok := e.(*ast.TemplateExpr)
	if !ok {
		t.Fatalf("got %T", e)
	}
	// `\${...}` 转义后不产生插值；`\`` 转义为反引号
	var stringsFound []string
	for _, p := range te.Parts {
		if sl, ok := p.(*ast.StringLit); ok {
			stringsFound = append(stringsFound, sl.Value)
		}
	}
	joined := ""
	for _, s := range stringsFound {
		joined += s
	}
	if !strings.Contains(joined, "${literal}") {
		t.Fatalf("escaped interpolation missing: parts=%q", stringsFound)
	}
	if !strings.Contains(joined, "`") {
		t.Fatalf("escaped backtick missing: parts=%q", stringsFound)
	}
	if !strings.Contains(joined, "\n") {
		t.Fatalf("escaped newline missing: parts=%q", stringsFound)
	}
}

func TestParseGenericMethodCallAndScope(t *testing.T) {
	// obj.method<Type>(...) / obj.field<Type>
	e := exprOf(t, "obj.method<i32>(1)")
	ce, ok := e.(*ast.CallExpr)
	if !ok {
		t.Fatalf("got %T", e)
	}
	me, ok := ce.Fun.(*ast.MemberExpr)
	if !ok || me.Name != "method" || len(me.TypeArgs) != 1 {
		t.Fatalf("member call = %#v", ce.Fun)
	}
	// Scope-generic: Color::parse<i32>(s)
	se := exprOf(t, "Color::parse<i32>(s)")
	if _, ok := se.(*ast.CallExpr); !ok {
		t.Fatalf("scope generic call = %#v", se)
	}
}

func TestParseStaticMethodWithGenericReturn(t *testing.T) {
	f := parseSrc(t, `class Factory {
    static vector<i32> make(i32 n) { return vector<i32>{}; }
    static i32 count = 0;
}
`)
	cd := f.Decls[0].(*ast.ClassDecl)
	if len(cd.Methods) != 1 || cd.Methods[0].Name != "make" || !cd.Methods[0].Static {
		t.Fatalf("methods = %+v", cd.Methods)
	}
	if cd.Methods[0].ReturnType == nil || cd.Methods[0].ReturnType.Name != "vector" {
		t.Fatalf("return type = %#v", cd.Methods[0].ReturnType)
	}
	if len(cd.StaticFields) != 1 || cd.StaticFields[0].Name != "count" {
		t.Fatalf("static fields = %+v", cd.StaticFields)
	}
}

func TestParseNestedScopesAndBlocks(t *testing.T) {
	stmts := stmtsOf(t, `
{
    auto x = 1;
    {
        auto y = 2;
    }
}
;;
label1: for (auto i : 0..10) {
    break label1;
}
`)
	if len(stmts) != 4 {
		t.Fatalf("stmts = %d, want 4: %+v", len(stmts), stmts)
	}
	if _, ok := stmts[0].(*ast.BlockStmt); !ok {
		t.Fatalf("stmts[0] = %T", stmts[0])
	}
	if _, ok := stmts[1].(*ast.EmptyStmt); !ok {
		t.Fatalf("stmts[1] = %T", stmts[1])
	}
	if _, ok := stmts[2].(*ast.EmptyStmt); !ok {
		t.Fatalf("stmts[2] = %T", stmts[2])
	}
	ls, ok := stmts[3].(*ast.LabeledStmt)
	if !ok || ls.Label != "label1" {
		t.Fatalf("stmts[3] = %#v", stmts[3])
	}
	if rf, ok := ls.Stmt.(*ast.RangeForStmt); !ok || rf.Iterable == nil {
		t.Fatalf("labeled range for = %#v", ls.Stmt)
	}
}

func TestParseIfWithInitAndElseIfChain(t *testing.T) {
	stmts := stmtsOf(t, `
if (auto n = get()) {
    a();
} else if (auto m = get()) {
    b();
} else if (k > 0) {
    c();
} else {
    d();
}
`)
	head := stmts[0].(*ast.IfStmt)
	if head.Init == nil || !head.Init.Auto {
		t.Fatalf("head init = %#v", head.Init)
	}
	level := 1
	cur := head.Else
	for {
		next, ok := cur.(*ast.IfStmt)
		if !ok {
			break
		}
		if level == 1 && (next.Init == nil || next.Init.Name != "m") {
			t.Fatalf("second branch init = %#v", next.Init)
		}
		level++
		if next.Else == nil {
			t.Fatalf("branch %d missing else", level)
		}
		cur = next.Else
	}
	if level != 3 {
		t.Fatalf("else-if depth = %d, want 3", level)
	}
	if _, ok := cur.(*ast.BlockStmt); !ok {
		t.Fatalf("final else = %T", cur)
	}
}

func TestParseErrorsRecoverWithoutHang(t *testing.T) {
	// 错误输入应当收敛并产生诊断，而不是死循环或 panic。
	badInputs := []string{
		`void main( {`,
		`struct S { i32 ; }`,
		`void main() { auto x = [1, 2; }`,
		`void main() { if () {} }`,
		`void main() { switch (x) { case : break; } }`,
		`class C { ~ { } }`,
		`void main() { auto { } = x; }`,
		`void main() { x = ; y = ; }`,
		`import { } from ;`,
		`void main() { `,
	}
	for _, src := range badInputs {
		list := &diag.List{}
		f := Parse("bad.xmcpp", src, list)
		if f == nil {
			t.Fatalf("Parse returned nil for %q", src)
		}
		if !list.HasErrors() {
			t.Fatalf("expected diagnostics for %q", src)
		}
	}
}

// ---------------------------------------------------------------------------
// 类外成员函数定义（同文件）
// ---------------------------------------------------------------------------

func TestParseOutOfClassMemberFunctions(t *testing.T) {
	f := parseSrc(t, `class Counter {
public:
    Counter(i32 v);
    ~Counter();
    i32 get() const;
    void add(i32 n);
    i32 operator+(Counter other) const;
private:
    i32 value;
};

Counter::Counter(i32 v) : value(v) {}

Counter::~Counter() {
    println("bye");
}

i32 Counter::get() const {
    return value;
}

void Counter::add(i32 n) {
    value += n;
}

i32 Counter::operator+(Counter other) const {
    return value + other.value;
}
`)
	if len(f.Decls) != 6 {
		t.Fatalf("decls = %d, want 6: %T", len(f.Decls), f.Decls)
	}
	cls := f.Decls[0].(*ast.ClassDecl)
	if cls.Name != "Counter" || len(cls.Constructors) != 1 || cls.Destructor == nil {
		t.Fatalf("class = %+v", cls)
	}
	if cls.Constructors[0].Body != nil || cls.Destructor.Body != nil {
		t.Fatalf("in-class declarations should have no body")
	}
	ctor := f.Decls[1].(*ast.FuncDecl)
	if !ctor.IsCtor || ctor.Receiver != "Counter" || ctor.Name != "Counter" || ctor.Body == nil {
		t.Fatalf("ctor = %+v", ctor)
	}
	if len(ctor.InitList) != 1 || ctor.InitList[0].Name != "value" {
		t.Fatalf("ctor init list = %+v", ctor.InitList)
	}
	dtor := f.Decls[2].(*ast.FuncDecl)
	if !dtor.IsDtor || dtor.Receiver != "Counter" || dtor.DestructorNm != "~Counter" || dtor.Body == nil {
		t.Fatalf("dtor = %+v", dtor)
	}
	get := f.Decls[3].(*ast.FuncDecl)
	if get.Receiver != "Counter" || get.Name != "get" || !get.ConstMethod || get.ReturnType == nil || get.ReturnType.Name != "i32" || get.Body == nil {
		t.Fatalf("get = %+v", get)
	}
	add := f.Decls[4].(*ast.FuncDecl)
	if add.Receiver != "Counter" || add.Name != "add" || add.ReturnType == nil || add.ReturnType.Name != "void" || add.Body == nil {
		t.Fatalf("add = %+v", add)
	}
	op := f.Decls[5].(*ast.FuncDecl)
	if op.Receiver != "Counter" || op.Operator != "+" || op.Name != "operator+" || op.ReturnType == nil || op.ReturnType.Name != "i32" || op.Body == nil {
		t.Fatalf("operator = %+v", op)
	}
}
