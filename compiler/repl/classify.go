package repl

import (
	"sort"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/lexer"
	"github.com/xmcpp/xmcpp/compiler/parser"
)

const inputFileName = "repl_input.xmcpp"

func lexTokens(file, src string) ([]lexer.Token, *diag.List) {
	list := &diag.List{}
	lx := lexer.New(file, src, list)
	var toks []lexer.Token
	for {
		t := lx.Next()
		toks = append(toks, t)
		if t.Kind == lexer.TokEOF {
			break
		}
	}
	return toks, list
}

func lastSignificantToken(src string) (lexer.Token, bool) {
	toks, _ := lexTokens(inputFileName, src)
	for i := len(toks) - 1; i >= 0; i-- {
		if toks[i].Kind != lexer.TokEOF {
			return toks[i], true
		}
	}
	return lexer.Token{}, false
}

// normalizeInput appends a statement terminator when the input does not end
// with a semicolon. A newline is inserted first so trailing line comments do
// not swallow the added semicolon.
func normalizeInput(input string) string {
	t := strings.TrimSpace(input)
	if t == "" {
		return ""
	}
	if last, ok := lastSignificantToken(t); ok && last.Kind == lexer.TokSemicolon {
		return t
	}
	return t + "\n;"
}

// expressionSource strips a single trailing semicolon from an expression input
// while keeping any earlier comments or formatting intact.
func expressionSource(input string) string {
	t := strings.TrimSpace(input)
	toks, _ := lexTokens(inputFileName, t)
	for i := len(toks) - 1; i >= 0; i-- {
		if toks[i].Kind == lexer.TokEOF {
			continue
		}
		if toks[i].Kind == lexer.TokSemicolon {
			cut := toks[i].Pos.Offset
			if cut >= 0 && cut <= len(t) {
				return strings.TrimSpace(t[:cut])
			}
		}
		break
	}
	return t
}

func parseTop(src string) (*ast.File, *diag.List) {
	list := &diag.List{}
	f := parser.Parse(inputFileName, src, list)
	return f, list
}

// rootTypeName returns the leading named type of a type reference, following
// pointer/optional wrappers and ignoring generic arguments.
func rootTypeName(t *ast.TypeRef) string {
	for t != nil {
		switch t.Kind {
		case ast.TypePointer, ast.TypeOptional:
			t = t.Elem
			continue
		}
		if t.Name != "" {
			name := t.Name
			if i := strings.IndexAny(name, ".:"); i > 0 {
				name = name[:i]
			}
			return name
		}
		t = t.Elem
	}
	return ""
}

func (s *Session) isKnownValue(name string) bool {
	_, ok := s.globalTypes[name]
	return ok || s.funcNames[name]
}

// ambiguousDeclAsExpr catches inputs such as `a * b;` or `a < b > c;` that the
// top-level parser accepts as typed variable declarations even though the
// leading identifier is an existing runtime value.
func (s *Session) ambiguousDeclAsExpr(f *ast.File) bool {
	if f == nil || len(f.Imports) > 0 || len(f.Decls) == 0 {
		return false
	}
	for _, d := range f.Decls {
		vd, ok := d.(*ast.VarDecl)
		if !ok || vd == nil || vd.Auto || vd.Type == nil {
			continue
		}
		root := rootTypeName(vd.Type)
		if root != "" && s.isKnownValue(root) {
			return true
		}
	}
	return false
}

// looksLikeDeclStart is used to choose between reporting top-level parser
// errors and trying the input as a statement/expression inside a probe body.
func looksLikeDeclStart(src string) bool {
	toks, _ := lexTokens(inputFileName, src)
	i := 0
	for i < len(toks) {
		switch toks[i].Kind {
		case lexer.TokExport, lexer.TokAsync, lexer.TokStatic, lexer.TokVirtual,
			lexer.TokOverride, lexer.TokFinal:
			i++
			continue
		}
		break
	}
	if i >= len(toks) {
		return false
	}
	switch toks[i].Kind {
	case lexer.TokAuto:
		// `auto [a, b] = ...` and `auto {x, y} = ...` are destructuring
		// statements that must be parsed inside a probe body, not as a
		// top-level declaration.
		if i+1 < len(toks) && (toks[i+1].Kind == lexer.TokLBracket || toks[i+1].Kind == lexer.TokLBrace) {
			return false
		}
		return true
	case lexer.TokConst:
		// `const [a, b] = ...` / `const {x, y} = ...` are destructuring
		// statements evaluated inside a probe body; only a plain typed const
		// declaration (e.g. `const i32 x = 1;`) is a top-level declaration.
		if i+1 < len(toks) && (toks[i+1].Kind == lexer.TokLBracket || toks[i+1].Kind == lexer.TokLBrace) {
			return false
		}
		return true
	case lexer.TokClass, lexer.TokStruct, lexer.TokInterface, lexer.TokEnum,
		lexer.TokType, lexer.TokImport, lexer.TokModule, lexer.TokExtern,
		lexer.TokVoid:
		return true
	case lexer.TokIdent:
		// `Foo bar(...)` / `Foo bar;` style declarations. Expressions such as
		// `string(5)` or `Color::Red` do not match this shape.
		if i+1 < len(toks) && toks[i+1].Kind == lexer.TokIdent {
			return true
		}
	}
	return false
}

func typeRefString(t *ast.TypeRef) string {
	if t == nil {
		return "auto"
	}
	switch t.Kind {
	case ast.TypePointer:
		return typeRefString(t.Elem) + "*"
	case ast.TypeOptional:
		e := t.Elem
		if e == nil {
			e = t
		}
		return typeRefString(e) + "?"
	case ast.TypeTuple:
		parts := make([]string, 0, len(t.Args))
		for _, a := range t.Args {
			parts = append(parts, typeRefString(a))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case ast.TypeFunc:
		parts := make([]string, 0, len(t.ParamTypes))
		for _, p := range t.ParamTypes {
			parts = append(parts, typeRefString(p))
		}
		return "(" + strings.Join(parts, ", ") + ") -> " + typeRefString(t.Result)
	}
	s := t.Name
	if len(t.Args) > 0 {
		parts := make([]string, 0, len(t.Args))
		for _, a := range t.Args {
			parts = append(parts, typeRefString(a))
		}
		s += "<" + strings.Join(parts, ", ") + ">"
	}
	if t.Ptr && !strings.HasSuffix(s, "*") {
		s += "*"
	}
	if t.Optional && !strings.HasSuffix(s, "?") {
		s += "?"
	}
	return s
}

func formatFuncDecl(fd *ast.FuncDecl) string {
	if fd == nil {
		return ""
	}
	var b strings.Builder
	if fd.Receiver != "" {
		switch {
		case fd.IsCtor:
			b.WriteString(fd.Receiver + "::" + fd.Receiver)
		case fd.IsDtor:
			b.WriteString(fd.Receiver + "::~" + fd.Receiver)
		default:
			b.WriteString(fd.Receiver + "::" + fd.Name)
		}
	} else {
		if fd.ReturnType != nil {
			b.WriteString(typeRefString(fd.ReturnType))
			b.WriteString(" ")
		}
		b.WriteString(fd.Name)
	}
	b.WriteString("(")
	for i, p := range fd.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		if p.Variadic {
			b.WriteString("...")
		}
		if p.Name != "" {
			b.WriteString(p.Name)
		}
		if p.Type != nil {
			if p.Name != "" {
				b.WriteString(": ")
			}
			b.WriteString(typeRefString(p.Type))
		}
	}
	b.WriteString(")")
	return b.String()
}

// funcKey identifies a function signature for replacement in the REPL.
// It covers free functions, out-of-class member definitions and operators so
// re-submitting an implementation replaces only that definition.
func funcKey(fd *ast.FuncDecl) string {
	if fd == nil || fd.IsCtor || fd.IsDtor {
		return ""
	}
	var b strings.Builder
	if fd.Receiver != "" {
		b.WriteString(fd.Receiver)
		b.WriteString("::")
	}
	if fd.Operator != "" {
		b.WriteString("operator")
		b.WriteString(fd.Operator)
	} else {
		b.WriteString(fd.Name)
	}
	for _, p := range fd.Params {
		b.WriteString("|")
		if p.Variadic {
			b.WriteString("...")
		}
		b.WriteString(typeRefString(p.Type))
	}
	return b.String()
}

// containerInitFor synthesizes a default constructor for uninitialized global
// container variables, because global containers default to nil pointers.
func containerInitFor(vd *ast.VarDecl) string {
	if vd == nil || vd.Auto || vd.Type == nil || vd.Init != nil || vd.Const {
		return ""
	}
	switch rootTypeName(vd.Type) {
	case "vector", "map", "set", "array":
		return vd.Name + " = " + typeRefString(vd.Type) + "();"
	}
	return ""
}

// rewriteRelativeImports resolves REPL-relative imports ("./x", "../x") to
// paths relative to the synthetic module work directory. The module loader
// resolves relative imports against the entry file's directory, which for the
// REPL is a temporary directory rather than the user's working directory.
func (s *Session) rewriteRelativeImports(src string) string {
	if !strings.Contains(src, "import") {
		return src
	}
	toks, _ := lexTokens(inputFileName, src)
	var repls []struct {
		start, end int
		text       string
	}
	consider := func(tok lexer.Token) {
		if tok.Kind != lexer.TokString {
			return
		}
		raw := tok.Lit
		if !strings.HasPrefix(raw, "./") && !strings.HasPrefix(raw, "../") {
			return
		}
		start, end := stringTokenBounds(src, tok)
		if start < 0 || end <= start {
			return
		}
		abs := raw
		if !filepathIsAbs(abs) {
			abs = joinPath(s.projectRoot, raw)
		}
		rel, err := relPath(s.workDir, abs)
		if err != nil {
			return
		}
		rel = slashPath(rel)
		if !strings.HasPrefix(rel, ".") {
			rel = "./" + rel
		}
		repls = append(repls, struct {
			start, end int
			text       string
		}{start, end, "\"" + rel + "\""})
	}
	for i, tok := range toks {
		if tok.Kind != lexer.TokImport {
			continue
		}
		// `import "path" ...` or `import { ... } from "path" ...`
		j := i + 1
		for j < len(toks) && toks[j].Kind != lexer.TokEOF && toks[j].Kind != lexer.TokSemicolon {
			if toks[j].Kind == lexer.TokFrom || j == i+1 || toks[j].Kind == lexer.TokString {
				if toks[j].Kind == lexer.TokString {
					consider(toks[j])
					break
				}
			}
			j++
		}
	}
	if len(repls) == 0 {
		return src
	}
	sort.Slice(repls, func(i, j int) bool { return repls[i].start > repls[j].start })
	out := src
	for _, r := range repls {
		if r.start >= 0 && r.end <= len(out) && r.start <= r.end {
			out = out[:r.start] + r.text + out[r.end:]
		}
	}
	return out
}

func stringTokenBounds(src string, tok lexer.Token) (int, int) {
	start := tok.Pos.Offset
	if start >= 0 && start < len(src) && (src[start] == '"' || src[start] == '`') {
		q := src[start]
		end := start + 1
		for end < len(src) {
			if src[end] == '\\' {
				end += 2
				continue
			}
			if src[end] == q {
				end++
				return start, end
			}
			end++
		}
	}
	if start >= 0 && tok.Pos.Len > 0 && start+tok.Pos.Len <= len(src) {
		return start, start + tok.Pos.Len
	}
	return -1, -1
}
