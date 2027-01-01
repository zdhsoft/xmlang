package repl

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/driver"
	"github.com/xmcpp/xmcpp/compiler/lexer"
)

// EvalOutcome reports the result of evaluating one REPL input.
type EvalOutcome struct {
	OK   bool
	Exit bool
}

// Session holds persistent REPL state between turns. Every turn is compiled
// and executed in a fresh process with the committed declarations and
// mutating statements replayed under runtime output muting.
type Session struct {
	opts        driver.Options
	projectRoot string
	workDir     string
	tools       *toolchain
	outw        io.Writer
	errw        io.Writer

	chunks         []chunk
	containerInits []string
	funcChunkIdx   map[string]int
	typeChunkIdx   map[string]int
	funcNames      map[string]bool
	typeNames      map[string]bool
	globalTypes    map[string]string
	funcSigs       map[string]string
	timeout        time.Duration
}

// NewSession creates a REPL session backed by a private temporary directory.
func NewSession(opts driver.Options, out, errw io.Writer) (*Session, error) {
	if out == nil {
		out = os.Stdout
	}
	if errw == nil {
		errw = os.Stderr
	}
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	workDir, err := os.MkdirTemp("", "xmcpp-repl-*")
	if err != nil {
		return nil, err
	}
	s := &Session{
		opts:         opts,
		projectRoot:  wd,
		workDir:      workDir,
		outw:         out,
		errw:         errw,
		funcChunkIdx: map[string]int{},
		typeChunkIdx: map[string]int{},
		funcNames:    map[string]bool{},
		typeNames:    map[string]bool{},
		globalTypes:  map[string]string{},
		funcSigs:     map[string]string{},
		timeout:      5 * time.Second,
	}
	s.tools = newToolchain(&opts, workDir)
	return s, nil
}

// Close releases temporary build artifacts held by the session.
func (s *Session) Close() {
	if s.workDir != "" {
		_ = os.RemoveAll(s.workDir)
		s.workDir = ""
	}
}

// SetTimeout overrides the per-turn execution timeout (used by tests).
func (s *Session) SetTimeout(d time.Duration) { s.timeout = d }

// Reset clears all committed REPL state while keeping the object cache.
func (s *Session) Reset() {
	s.chunks = nil
	s.containerInits = nil
	s.funcChunkIdx = map[string]int{}
	s.typeChunkIdx = map[string]int{}
	s.funcNames = map[string]bool{}
	s.typeNames = map[string]bool{}
	s.globalTypes = map[string]string{}
	s.funcSigs = map[string]string{}
}

// Source returns the cumulative committed source code.
func (s *Session) Source() string {
	var parts []string
	for _, c := range s.chunks {
		if strings.TrimSpace(c.src) != "" {
			parts = append(parts, strings.TrimSpace(c.src))
		}
	}
	return strings.Join(parts, "\n\n")
}

// Vars returns sorted "name: type" descriptions of active global variables.
func (s *Session) Vars() []string {
	names := make([]string, 0, len(s.globalTypes))
	for name := range s.globalTypes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name+": "+s.globalTypes[name])
	}
	return out
}

// Funcs returns sorted user-defined function signatures in the session.
func (s *Session) Funcs() []string {
	out := make([]string, 0, len(s.funcSigs))
	for _, sig := range s.funcSigs {
		out = append(out, sig)
	}
	sort.Strings(out)
	return out
}

// Eval processes one complete REPL input (meta-command, declaration,
// statement or expression).
func (s *Session) Eval(input string) EvalOutcome {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return EvalOutcome{OK: true}
	}
	if strings.HasPrefix(trimmed, ".") {
		return s.handleMeta(trimmed)
	}
	raw := trimmed
	norm := normalizeInput(raw)
	// Multiple top-level statements on one line (e.g. `i32 x = 1; x = 2;`
	// or `i32 a = 4; i32 b = 5; a * b`) are evaluated one by one so that
	// declarations become visible to later pieces of the same input.
	if parts := splitTopLevelStatements(norm); len(parts) > 1 {
		ok := true
		for _, part := range parts {
			out := s.Eval(part)
			if out.Exit {
				return out
			}
			if !out.OK {
				ok = false
			}
		}
		return EvalOutcome{OK: ok}
	}
	f, list := parseTop(norm)
	hasTopDecl := len(f.Imports) > 0 || len(f.Decls) > 0
	ambiguous := s.ambiguousDeclAsExpr(f) || s.declParseWorkaround(norm, f, list)
	if len(list.Items) == 0 && hasTopDecl && !ambiguous {
		if len(f.Imports) == 0 && len(f.Decls) > 1 {
			if parts := splitDeclSources(norm, len(f.Decls)); len(parts) > 0 {
				ok := true
				for _, part := range parts {
					out := s.Eval(part)
					if out.Exit {
						return out
					}
					if !out.OK {
						ok = false
					}
				}
				return EvalOutcome{OK: ok}
			}
		}
		if len(f.Imports) == 0 && len(f.Decls) == 1 {
			return EvalOutcome{OK: s.handleDecl(raw, f.Decls[0])}
		}
		return EvalOutcome{OK: s.handleModuleChunk(raw, f)}
	}
	if len(list.Items) > 0 && looksLikeDeclStart(trimmed) && !ambiguous {
		s.writeTopParseDiags(list)
		return EvalOutcome{}
	}
	// Statements and expressions are parsed inside a probe function; explicit
	// wrapping is used when a top-level declaration parse was ambiguous.
	return s.evalStatement(trimmed, norm, ambiguous)
}

// splitDeclSources splits a source containing several top-level declarations
// (e.g. `void f() {} void g() {}`) into individual declaration sources using
// lexer token offsets, so each declaration can be committed (and later
// replaced) independently.
func splitDeclSources(src string, want int) []string {
	if want <= 1 {
		return nil
	}
	toks, _ := lexTokens(inputFileName, src)
	var parts []string
	start := -1
	depth := 0
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Kind == lexer.TokEOF {
			break
		}
		if start < 0 {
			if t.Kind == lexer.TokSemicolon {
				continue
			}
			start = t.Pos.Offset
		}
		switch t.Kind {
		case lexer.TokLBrace, lexer.TokLParen, lexer.TokLBracket:
			depth++
		case lexer.TokRBrace, lexer.TokRParen, lexer.TokRBracket:
			if depth > 0 {
				depth--
			}
			if depth == 0 && t.Kind == lexer.TokRBrace {
				end := t.Pos.Offset + 1
				if i+1 < len(toks) && toks[i+1].Kind == lexer.TokSemicolon {
					end = toks[i+1].Pos.Offset + 1
					i++
				}
				if start >= 0 && start < end && end <= len(src) {
					if part := strings.TrimSpace(src[start:end]); part != "" {
						parts = append(parts, part)
					}
				}
				start = -1
			}
		case lexer.TokSemicolon:
			if depth == 0 && start >= 0 {
				end := t.Pos.Offset + 1
				if end <= len(src) {
					if part := strings.TrimSpace(src[start:end]); part != "" {
						parts = append(parts, part)
					}
				}
				start = -1
			}
		}
	}
	if start >= 0 && start < len(src) {
		if part := strings.TrimSpace(src[start:]); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) != want {
		return nil
	}
	return parts
}

// splitTopLevelStatements splits src on semicolons that are not nested inside
// brackets, strings, or comments. Each returned piece keeps its terminator
// when present so declarations remain valid top-level inputs.
func splitTopLevelStatements(src string) []string {
	var parts []string
	start := 0
	depth := 0
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		if c == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			q := c
			i++
			for i < n {
				if q != '`' && src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				// Do not split `if (cond) a; else b;`: a semicolon followed by
				// `else` belongs to the same if/else statement.
				j := i + 1
				for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
					j++
				}
				if j+4 <= len(src) && src[j:j+4] == "else" && (j+4 == len(src) || !isIdentChar(src, j+4)) {
					i++
					continue
				}
				// Do not split `do stmt; while (cond);`: the semicolon after a
				// non-block `do` body is followed by its `while` clause.
				if segmentStartsDo(src[start:i]) &&
					j+5 <= len(src) && src[j:j+5] == "while" && (j+5 == len(src) || !isIdentChar(src, j+5)) {
					i++
					continue
				}
				// If the segment so far ends with a conditional header such as
				// `if (cond)` (or `for`/`while` without a body), don't split a
				// following single branching statement such as `{ ... }`.
				part := strings.TrimSpace(src[start:i])
				if part == "" || part == ";" {
					start = i + 1
					i++
					continue
				}
				// Do not split `if (cond) a; else b;` already handled above,
				// but do not split `if (c) a; b;` into `if (c) a;` and `b;`
				// when `if` has no block/else — actually splitting is OK in xmcpp.
				parts = append(parts, part+";")
				start = i + 1
			}
		}
		i++
	}
	if tail := strings.TrimSpace(src[start:]); tail != "" && tail != ";" {
		parts = append(parts, tail)
	}
	return parts
}

// segmentStartsDo reports whether the code segment begins with a `do` keyword.
func segmentStartsDo(seg string) bool {
	i := 0
	for i < len(seg) && (seg[i] == ' ' || seg[i] == '\t' || seg[i] == '\n' || seg[i] == '\r') {
		i++
	}
	if i+2 > len(seg) || seg[i:i+2] != "do" {
		return false
	}
	return i+2 == len(seg) || !isIdentChar(seg, i+2)
}

// declParseWorkaround recognizes expression-shaped inputs that the top-level
// parser mis-parses as generic declarations (for example `a * b > 1` where a
// declaration parse yields `a* b` followed by trailing errors) or where a
// top-level declaration parse fails. Such inputs are handed to the probe
// classifier unless they start with an unmistakable declaration keyword.
func (s *Session) declParseWorkaround(norm string, f *ast.File, list *diag.List) bool {
	if len(f.Imports) > 0 {
		return false
	}
	if len(list.Items) > 0 {
		// Declaration errors for a drop-in declaration should be reported by
		// the top-level path, not treated as expressions. Only expressions
		// whose first token is a known value are routed to the probe.
		toks, _ := lexTokens(inputFileName, norm)
		if len(toks) > 0 && toks[0].Kind == lexer.TokIdent && s.isKnownValue(toks[0].Lit) {
			return true
		}
		return false
	}
	// A clean top-level parse produced only VarDecl(s). If the first declared
	// variable's leading name is a known value, treat it as an expression.
	for _, d := range f.Decls {
		vd, ok := d.(*ast.VarDecl)
		if !ok || vd == nil || vd.Auto || vd.Type == nil {
			return false
		}
		if root := rootTypeName(vd.Type); root != "" && s.isKnownValue(root) {
			return true
		}
		return false
	}
	return false
}

func (s *Session) handleMeta(cmd string) EvalOutcome {
	fields := strings.Fields(cmd)
	name := fields[0]
	switch name {
	case ".exit", ".quit":
		return EvalOutcome{OK: true, Exit: true}
	case ".help":
		fmt.Fprint(s.outw, helpText)
		return EvalOutcome{OK: true}
	case ".clear":
		s.Reset()
		fmt.Fprintln(s.outw, "session cleared")
		return EvalOutcome{OK: true}
	case ".vars":
		for _, line := range s.Vars() {
			fmt.Fprintln(s.outw, line)
		}
		return EvalOutcome{OK: true}
	case ".funcs":
		for _, line := range s.Funcs() {
			fmt.Fprintln(s.outw, line)
		}
		return EvalOutcome{OK: true}
	case ".src":
		src := s.Source()
		if src != "" {
			fmt.Fprintln(s.outw, src)
		}
		return EvalOutcome{OK: true}
	default:
		fmt.Fprintf(s.errw, "error: unknown command %q (type .help for available commands)\n", name)
		return EvalOutcome{}
	}
}

const helpText = `xmcpp REPL commands:
  .help    show this help
  .exit    exit the REPL
  .quit    exit the REPL
  .clear   clear the session state
  .vars    list active variables and their types
  .funcs   list user-defined functions
  .src     show cumulative committed source

Enter expressions, statements or declarations. Unsemicoloned input gets an
automatic semicolon; incomplete brackets/operators continue on the next line.
`

// registerDeclMeta records names and signatures for a committed declaration.
func (s *Session) registerDeclMeta(d ast.Decl, chunkIdx int) {
	switch v := d.(type) {
	case *ast.VarDecl:
		// Session variables are tracked through the checker's global table
		// (updateGlobalTypes), so redeclaration checks do not need a separate
		// name index that could go stale after function replacement.
	case *ast.FuncDecl:
		if v.Receiver == "" && !v.IsCtor && !v.IsDtor {
			s.funcNames[v.Name] = true
		}
		sigKey, sig := funcSignature(v)
		if sigKey != "" {
			s.funcSigs[sigKey] = sig
			if !v.IsCtor && !v.IsDtor && chunkIdx >= 0 {
				s.funcChunkIdx[sigKey] = chunkIdx
			}
		}
	case *ast.ClassDecl:
		s.typeNames[v.Name] = true
		if chunkIdx >= 0 {
			s.typeChunkIdx[v.Name] = chunkIdx
		}
		for _, m := range v.Methods {
			if key, sig := funcSignature(m); key != "" {
				s.funcSigs[key] = sig
			}
		}
		for _, m := range v.Constructors {
			if key, sig := funcSignature(m); key != "" {
				s.funcSigs[key] = sig
			}
		}
	case *ast.EnumDecl:
		s.typeNames[v.Name] = true
		if chunkIdx >= 0 {
			s.typeChunkIdx[v.Name] = chunkIdx
		}
	case *ast.TypeAliasDecl:
		s.typeNames[v.Name] = true
		if chunkIdx >= 0 {
			s.typeChunkIdx[v.Name] = chunkIdx
		}
	}
}

func funcSignature(fd *ast.FuncDecl) (string, string) {
	if fd == nil {
		return "", ""
	}
	sig := formatFuncDecl(fd)
	key := funcKey(fd)
	if key == "" {
		if fd.Receiver != "" {
			key = fd.Receiver + "::" + sig
		} else {
			key = fd.Name
		}
	}
	return key, sig
}

// handleDecl validates and commits a single top-level declaration, supporting
// function and type redefinition inside the session.
func (s *Session) handleDecl(norm string, d ast.Decl) bool {
	var replacedIdx = -1
	chunkKind := chunkDecl
	// User `main` conflicts with the synthetic driver main.
	if fd, ok := d.(*ast.FuncDecl); ok && fd.Receiver == "" && fd.Name == "main" {
		fmt.Fprintln(s.errw, "error: main cannot be redefined in the REPL")
		return false
	}
	switch v := d.(type) {
	case *ast.ImportDecl:
		chunkKind = chunkImport
	case *ast.VarDecl:
		if _, exists := s.globalTypes[v.Name]; exists {
			fmt.Fprintf(s.errw, "error: redefinition of variable %q\n", v.Name)
			return false
		}
	case *ast.FuncDecl:
		if key := funcKey(v); key != "" {
			if idx, ok := s.funcChunkIdx[key]; ok {
				replacedIdx = idx
			}
		}
	case *ast.ClassDecl:
		if idx, ok := s.typeChunkIdx[v.Name]; ok {
			replacedIdx = idx
		}
	case *ast.EnumDecl:
		if idx, ok := s.typeChunkIdx[v.Name]; ok {
			replacedIdx = idx
		}
	case *ast.TypeAliasDecl:
		if idx, ok := s.typeChunkIdx[v.Name]; ok {
			replacedIdx = idx
		}
	}

	newChunk := chunk{kind: chunkKind, src: norm}
	base := append([]chunk(nil), s.chunks...)
	if replacedIdx >= 0 {
		base = append(base[:replacedIdx], base[replacedIdx+1:]...)
	}
	tmpInits := append([]string(nil), s.containerInits...)
	if vd, ok := d.(*ast.VarDecl); ok {
		if init := containerInitFor(vd); init != "" {
			tmpInits = append(tmpInits, init)
		}
	}
	info, ok := s.runFull(base, tmpInits, &newChunk, "")
	if !ok {
		return false
	}
	idx := len(s.chunks)
	if replacedIdx >= 0 {
		s.chunks[replacedIdx] = newChunk
		idx = replacedIdx
	} else {
		s.chunks = append(s.chunks, newChunk)
	}
	s.containerInits = tmpInits
	s.registerDeclMeta(d, idx)
	s.updateGlobalTypes(info)
	return true
}

// handleModuleChunk commits a module-level input that may contain imports plus
// multiple declarations in one input.
func (s *Session) handleModuleChunk(norm string, f *ast.File) bool {
	var tmpInits = append([]string(nil), s.containerInits...)
	seenVars := map[string]bool{}
	for _, d := range f.Decls {
		switch v := d.(type) {
		case *ast.VarDecl:
			if _, exists := s.globalTypes[v.Name]; exists || seenVars[v.Name] {
				fmt.Fprintf(s.errw, "error: redefinition of variable %q\n", v.Name)
				return false
			}
			seenVars[v.Name] = true
			if init := containerInitFor(v); init != "" {
				tmpInits = append(tmpInits, init)
			}
		case *ast.FuncDecl:
			if v.Receiver == "" && v.Name == "main" {
				fmt.Fprintln(s.errw, "error: main cannot be redefined in the REPL")
				return false
			}
		}
	}
	kind := chunkDecl
	if len(f.Decls) == 0 {
		kind = chunkImport
	}
	newChunk := chunk{kind: kind, src: norm}
	info, ok := s.runFull(s.chunks, tmpInits, &newChunk, "")
	if !ok {
		return false
	}
	s.chunks = append(s.chunks, newChunk)
	s.containerInits = tmpInits
	idx := len(s.chunks) - 1
	for _, d := range f.Decls {
		s.registerDeclMeta(d, idx)
	}
	s.updateGlobalTypes(info)
	return true
}

// resolvePath joins a relative import path against the project root.
func joinPath(base, rel string) string {
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Clean(filepath.Join(base, rel))
}

func relPath(base, target string) (string, error) {
	return filepath.Rel(base, target)
}

func filepathIsAbs(p string) bool { return filepath.IsAbs(p) }

func slashPath(p string) string { return filepath.ToSlash(p) }
