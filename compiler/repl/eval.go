package repl

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/codegen"
	"github.com/xmcpp/xmcpp/compiler/desugar"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/lexer"
	"github.com/xmcpp/xmcpp/compiler/loader"
	"github.com/xmcpp/xmcpp/compiler/monomorph"
	"github.com/xmcpp/xmcpp/compiler/preprocess"
	"github.com/xmcpp/xmcpp/compiler/types"
)

const (
	probeSourceName = "repl_probe.xmcpp"
	evalSourceName  = "repl_eval.xmcpp"
	probeFuncName   = "__xm_repl_probe__"
	guardGlobalName = "__xmcpp_repl_guard"
)

type chunkKind int

const (
	chunkImport chunkKind = iota
	chunkDecl
	chunkStmt
)

type chunk struct {
	kind     chunkKind
	src      string
	execSrc  string   // optional rewritten source used when replaying statements
	exprStmt bool     // statement was parsed as an expression statement
	funcKey  string   // set when the chunk is a single replaceable function
	funcSigs []string // signatures of top-level/member functions in this chunk
}

// srcBuilder tracks 1-based line numbers while assembling a synthetic module.
type srcBuilder struct {
	b    strings.Builder
	line int
}

func newSrcBuilder() *srcBuilder { return &srcBuilder{line: 1} }

func (sb *srcBuilder) add(text string) int {
	start := sb.line
	sb.b.WriteString(text)
	if !strings.HasSuffix(text, "\n") {
		sb.b.WriteByte('\n')
		text += "\n"
	}
	sb.line += strings.Count(text, "\n")
	return start
}

func (sb *srcBuilder) String() string { return sb.b.String() }

type buildResult struct {
	src       string
	candStart int
	candEnd   int
}

// buildSynthetic assembles a complete module for a probe or evaluation turn.
func (s *Session) buildSynthetic(chunks []chunk, inits []string, probe bool, extraTop *chunk, mainCode string) buildResult {
	var br buildResult
	sb := newSrcBuilder()
	if probe {
		sb.add("// xmcpp repl probe")
	} else {
		sb.add("extern void xm_repl_set_mute(i64 mute);")
		sb.add("extern i64 xm_repl_mute_guard();")
		sb.add("extern void xm_repl_print_quoted(string s);")
		sb.add("i64 " + guardGlobalName + " = xm_repl_mute_guard();")
	}
	for _, c := range chunks {
		if c.kind == chunkStmt {
			continue
		}
		src := normalizeInput(c.src)
		sb.add(s.rewriteRelativeImports(src))
	}
	if extraTop != nil {
		src := s.rewriteRelativeImports(extraTop.src)
		if extraTop.kind == chunkImport || extraTop.kind == chunkDecl {
			src = normalizeInput(src)
			start := sb.add(src)
			br.candStart = start
			br.candEnd = sb.line - 1
		} else {
			sb.add(src)
		}
	}
	if probe {
		sb.add("void " + probeFuncName + "() {")
		br.candStart = sb.line
		sb.add(mainCode)
		br.candEnd = sb.line - 1
		sb.add("}")
		sb.add("void main() {}")
		br.src = sb.String()
		return br
	}
	sb.add("void main() {")
	for _, init := range inits {
		sb.add("    " + init)
	}
	sb.add("    xm_repl_set_mute(1);")
	for _, c := range chunks {
		if c.kind != chunkStmt {
			continue
		}
		replay := c.src
		if c.execSrc != "" {
			replay = c.execSrc
		}
		if c.exprStmt {
			sb.add("    (" + expressionSource(replay) + "\n);")
		} else {
			sb.add("    " + normalizeInput(replay))
		}
	}
	sb.add("    xm_repl_set_mute(0);")
	if mainCode != "" {
		br.candStart = sb.line
		sb.add(mainCode)
		br.candEnd = sb.line - 1
	}
	sb.add("}")
	br.src = sb.String()
	return br
}

func (s *Session) defines() map[string]string {
	out := map[string]string{}
	for _, item := range s.opts.Defines {
		if name, val := preprocess.ParseDefineFlag(item); name != "" {
			out[name] = val
		}
	}
	return out
}

func (s *Session) features() map[string]bool {
	out := map[string]bool{}
	for _, f := range s.opts.Features {
		f = strings.TrimSpace(f)
		if f != "" {
			out[f] = true
		}
	}
	return out
}

// checkSource writes and type-checks a synthetic module without generating IR.
func (s *Session) checkSource(path, src string) (*checker.Info, *diag.List, error) {
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		return nil, nil, err
	}
	list := &diag.List{}
	l := loader.New(loader.Options{
		StdlibRoot:       s.opts.DefaultStdlibRoot(),
		SearchPaths:      s.opts.SearchPaths,
		IncludePaths:     s.opts.SearchPaths,
		ProjectRoot:      s.projectRoot,
		WarningsAsErrors: s.opts.WarningsErr,
		PreprocessOpts: preprocess.Options{
			Defines:  s.defines(),
			Features: s.features(),
			Debug:    s.opts.Debug,
		},
	}, list)
	l.LoadEntry(path)
	for _, m := range l.AllModules() {
		if m.File != nil {
			desugar.File(m.File)
		}
	}
	info := checker.Check(l, list)
	if info != nil {
		_ = monomorph.Run(info)
	}
	return info, list, nil
}

func (s *Session) writeDiags(list *diag.List, synthPath string, candStart, candEnd int) {
	for _, d := range list.Sorted() {
		sev := "error"
		if d.Severity == diag.Warning {
			sev = "warning"
		}
		if synthPath != "" && d.File == synthPath {
			if candStart > 0 && d.Line >= candStart && (candEnd == 0 || d.Line <= candEnd) {
				rel := d.Line - candStart + 1
				if rel > 1 {
					fmt.Fprintf(s.errw, "%s: line %d: %s\n", sev, rel, d.Message)
				} else {
					fmt.Fprintf(s.errw, "%s: %s\n", sev, d.Message)
				}
			} else {
				fmt.Fprintf(s.errw, "%s: %s\n", sev, d.Message)
			}
			continue
		}
		fmt.Fprintf(s.errw, "%s\n", d.String())
	}
}

func (s *Session) writeTopParseDiags(list *diag.List) {
	for _, d := range list.Sorted() {
		sev := "error"
		if d.Severity == diag.Warning {
			sev = "warning"
		}
		if d.Line > 1 {
			fmt.Fprintf(s.errw, "%s: line %d: %s\n", sev, d.Line, d.Message)
		} else {
			fmt.Fprintf(s.errw, "%s: %s\n", sev, d.Message)
		}
	}
}

// runFull builds, checks, compiles and executes a synthetic module. It writes
// program stdout/stderr and diagnostics to the session writers. The returned
// info is non-nil only when compilation and execution both succeed.
func (s *Session) runFull(chunks []chunk, inits []string, extraTop *chunk, mainCode string) (*checker.Info, bool) {
	br := s.buildSynthetic(chunks, inits, false, extraTop, mainCode)
	path := filepath.Join(s.workDir, evalSourceName)
	info, list, err := s.checkSource(path, br.src)
	if err != nil {
		fmt.Fprintf(s.errw, "error: %v\n", err)
		return nil, false
	}
	if list.HasErrors() {
		s.writeDiags(list, path, br.candStart, br.candEnd)
		return nil, false
	}
	ir := codegen.Emit(info, list)
	if list.HasErrors() {
		s.writeDiags(list, path, br.candStart, br.candEnd)
		return nil, false
	}
	exe, lerr := s.tools.link(ir)
	if lerr != nil {
		if be, ok := lerr.(*buildError); ok {
			fmt.Fprintf(s.errw, "error: %s\n", sanitizeClangOutput(be.Output))
		} else {
			fmt.Fprintf(s.errw, "error: %v\n", lerr)
		}
		return nil, false
	}
	timeout := s.timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	res := runExecutable(ctx, exe)
	if res.Stdout != "" {
		fmt.Fprint(s.outw, res.Stdout)
	}
	if res.Stderr != "" {
		fmt.Fprint(s.errw, res.Stderr)
		if !strings.HasSuffix(res.Stderr, "\n") {
			fmt.Fprintln(s.errw)
		}
	}
	if res.TimedOut {
		fmt.Fprintf(s.errw, "runtime error: execution timed out after %v\n", timeout)
		return nil, false
	}
	if res.Err != nil {
		fmt.Fprintf(s.errw, "error: %v\n", res.Err)
		return nil, false
	}
	if res.ExitCode != 0 {
		// Runtime errors normally emit their own message on stderr; provide a
		// fallback for silent crashes (e.g. null dereference).
		lower := strings.ToLower(res.Stderr)
		if strings.TrimSpace(res.Stderr) == "" ||
			(!strings.Contains(lower, "runtime error") && !strings.Contains(lower, "uncaught exception")) {
			if res.ExitCode < 0 {
				fmt.Fprintln(s.errw, "runtime error: process terminated by signal")
			} else {
				fmt.Fprintf(s.errw, "runtime error: process exited with code %d\n", res.ExitCode)
			}
		}
		return nil, false
	}
	return info, true
}

func trimTrailingEmpty(stmts []ast.Stmt) []ast.Stmt {
	end := len(stmts)
	for end > 0 {
		if _, ok := stmts[end-1].(*ast.EmptyStmt); ok {
			end--
			continue
		}
		break
	}
	return stmts[:end]
}

func unwrapGroup(e ast.Expr) ast.Expr {
	for {
		g, ok := e.(*ast.GroupExpr)
		if !ok || g.X == nil {
			return e
		}
		e = g.X
	}
}

// isMutatingExpr reports whether e is an assignment or increment/decrement
// expression, which REPL turns execute for their side effects without printing.
func isMutatingExpr(e ast.Expr) bool {
	switch unwrapGroup(e).(type) {
	case *ast.AssignExpr, *ast.UpdateExpr:
		return true
	}
	return false
}

func exprType(info *checker.Info, e ast.Expr) *types.Type {
	if info == nil || e == nil {
		return nil
	}
	if t := info.Types[e]; t != nil {
		return t
	}
	inner := unwrapGroup(e)
	if inner != e {
		if t := info.Types[inner]; t != nil {
			return t
		}
	}
	if t := info.SwitchCases; t != nil { // no-op; keeps compiler from pruning structs
		_ = t
	}
	return nil
}

func (s *Session) updateGlobalTypes(info *checker.Info) {
	if info == nil || info.Entry == nil {
		return
	}
	m := map[string]string{}
	for name, vi := range info.Entry.Globals {
		if strings.HasPrefix(name, "__xmcpp") || strings.HasPrefix(name, "__xm_repl") {
			continue
		}
		if vi != nil && vi.Type != nil {
			m[name] = vi.Type.String()
		}
	}
	for _, vars := range info.Destructs {
		for _, vi := range vars {
			if vi == nil || vi.Name == "" || !vi.Global {
				continue
			}
			typ := "unknown"
			if vi.Type != nil {
				typ = vi.Type.String()
			}
			m[vi.Name] = typ
		}
	}
	s.globalTypes = m
}

func (s *Session) evalStatement(input, norm string, forceExpr bool) EvalOutcome {
	probeCode := norm
	if forceExpr {
		expr := expressionSource(input)
		// Probing `(<expr>);` forces expression parsing even for inputs the
		// parser would otherwise interpret as declarations (`a * b`, `a < b > c`).
		// `(<expr>)` as an ExprStmt is kept as an expression by the parser.
		probeCode = "(" + expr + "\n);"
	}
	br := s.buildSynthetic(s.chunks, s.containerInits, true, nil, probeCode)
	path := filepath.Join(s.workDir, probeSourceName)
	info, list, err := s.checkSource(path, br.src)
	if err != nil {
		fmt.Fprintf(s.errw, "error: %v\n", err)
		return EvalOutcome{}
	}
	if list.HasErrors() {
		s.writeDiags(list, path, br.candStart, br.candEnd)
		return EvalOutcome{}
	}

	printMode := 0 // 0 = statement/void, 1 = normal, 2 = quoted, 3 = enum name
	var destructNames []string
	var destructTypes []string
	destructAssign := false
	if info != nil && info.Entry != nil && info.Entry.File != nil {
		var probeDecl *ast.FuncDecl
		for _, d := range info.Entry.File.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Name == probeFuncName && fd.Receiver == "" {
				probeDecl = fd
				break
			}
		}
		if probeDecl != nil && probeDecl.Body != nil {
			stmts := trimTrailingEmpty(probeDecl.Body.Stmts)
			if len(stmts) == 1 {
				switch st := stmts[0].(type) {
				case *ast.ExprStmt:
					// Mutating expressions (`x = 1`, `x += 2`, `x++`, `++x`)
					// run for their side effects without auto-printing.
					if isMutatingExpr(st.X) {
						break
					}
					if t := exprType(info, st.X); t != nil && t.Kind != types.KindVoid {
						switch t.Kind {
						case types.KindString:
							printMode = 2
						case types.KindEnum:
							printMode = 3
						default:
							printMode = 1
						}
					}
				case *ast.DeclStmt:
					// `auto __xm_repl_probe_val__ = (<expr>);` used when a
					// top-level declaration parse was ambiguous.
					if vd, ok := st.Decl.(*ast.VarDecl); ok && vd.Init != nil {
						if t := exprType(info, vd.Init); t != nil && t.Kind != types.KindVoid {
							switch t.Kind {
							case types.KindString:
								printMode = 2
							case types.KindEnum:
								printMode = 3
							default:
								printMode = 1
							}
						}
					}
				case *ast.DestructureStmt:
					if !st.Assign {
						destructAssign = true
						for _, vi := range info.Destructs[st] {
							if vi == nil {
								continue
							}
							typ := "unknown"
							if vi.Type != nil && vi.Type.Kind != types.KindUnknown {
								typ = vi.Type.String()
							}
							destructNames = append(destructNames, vi.Name)
							destructTypes = append(destructTypes, typ)
						}
					}
				}
			}
		}
	}

	// Destructuring declarations need persistent global declarations so the
	// bound names remain visible in later REPL turns.
	var prependChunks []chunk
	if len(destructNames) > 0 {
		seen := map[string]bool{}
		for i, name := range destructNames {
			if _, exists := s.globalTypes[name]; exists || seen[name] {
				fmt.Fprintf(s.errw, "error: redefinition of variable %q\n", name)
				return EvalOutcome{}
			}
			seen[name] = true
			prependChunks = append(prependChunks, chunk{
				kind: chunkDecl,
				src:  destructTypes[i] + " " + name + ";",
			})
		}
	}

	expr := expressionSource(input)
	var mainCode string
	switch printMode {
	case 2:
		mainCode = "xm_repl_print_quoted(\n" + expr + "\n);"
	case 3:
		mainCode = "println((\n" + expr + "\n).name());"
	case 1:
		mainCode = "println(\n" + expr + "\n);"
	default:
		if forceExpr {
			mainCode = "(" + expr + "\n);"
		} else if destructAssign {
			// Convert `auto [a, b] = v;` / `auto {x, y} = o;` into a
			// destructuring assignment into the declared globals.
			if rewritten, ok := rewriteDestructureAssign(norm); ok {
				mainCode = rewritten
			} else {
				mainCode = norm
			}
		} else {
			mainCode = norm
		}
	}
	chunks := append(append([]chunk(nil), s.chunks...), prependChunks...)
	info2, ok := s.runFull(chunks, s.containerInits, nil, mainCode)
	if !ok {
		return EvalOutcome{}
	}
	// Store the original input for `.src`; module synthesis applies the
	// automatic semicolon normalization when the session is rebuilt.
	execSrc := ""
	if destructAssign {
		execSrc, _ = rewriteDestructureAssign(norm)
	}
	s.chunks = append(chunks, chunk{kind: chunkStmt, src: strings.TrimSpace(input), execSrc: execSrc, exprStmt: forceExpr})
	s.updateGlobalTypes(info2)
	return EvalOutcome{OK: true}
}

// rewriteDestructureAssign turns a destructuring declaration such as
// `auto [a, b] = v;`, `const {x, y} = o;` or `[i32, i32] [a, b] = pair();`
// into a destructuring assignment into predeclared names (`[a, b] = v;`).
func rewriteDestructureAssign(norm string) (string, bool) {
	toks, _ := lexTokens(inputFileName, norm)
	eqIdx := -1
	depth := 0
	var lastGroupOpen, lastGroupClose int = -1, -1
	for i, tok := range toks {
		switch tok.Kind {
		case lexer.TokLParen, lexer.TokLBracket, lexer.TokLBrace:
			if depth == 0 {
				lastGroupOpen = i
				lastGroupClose = -1
			}
			depth++
		case lexer.TokRParen, lexer.TokRBracket, lexer.TokRBrace:
			if depth > 0 {
				depth--
			}
			if depth == 0 && lastGroupOpen >= 0 {
				lastGroupClose = i
			}
		case lexer.TokAssign:
			if depth == 0 {
				eqIdx = i
			}
		}
		if eqIdx >= 0 {
			break
		}
	}
	if eqIdx < 0 || lastGroupOpen < 0 || lastGroupClose < 0 || lastGroupClose > eqIdx {
		return "", false
	}
	openTok := toks[lastGroupOpen]
	start := openTok.Pos.Offset
	if start < 0 || start >= len(norm) {
		return "", false
	}
	if norm[start] != '[' && norm[start] != '{' {
		return "", false
	}
	return strings.TrimSpace(norm[start:]), true
}
