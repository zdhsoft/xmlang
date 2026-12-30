// Package preprocess implements xmcpp compile-time switches:
// #define, #const, #import, #ifdef/#ifndef/#if/#elif/#else/#endif and feature flags.
// It is intentionally not a general-purpose macro processor: no text substitution.
package preprocess

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/zdhsoft/xmutilsgo/xm"
)

const (
	VersionCode = 100
	VersionText = "1.0.0"
)

// Priority levels, highest first.
type Priority int

const (
	PriSystem Priority = iota
	PriConst
	PriCLI
	PriDefFile
	PriSource
)

// ValueKind is the type of a compile-time switch.
type ValueKind int

const (
	KindInt ValueKind = iota
	KindString
	KindBool
)

// Value is a compile-time switch value.
type Value struct {
	Kind     ValueKind
	Int      int64
	Str      string
	Bool     bool
	Defined  bool
	Priority Priority
}

func (v Value) AsInt() int64 {
	switch v.Kind {
	case KindBool:
		if v.Bool {
			return 1
		}
		return 0
	case KindString:
		return 0
	default:
		return v.Int
	}
}

func (v Value) AsBool() bool {
	switch v.Kind {
	case KindBool:
		return v.Bool
	case KindString:
		return v.Str != ""
	default:
		return v.Int != 0
	}
}

// Options configures a preprocessing run.
type Options struct {
	Defines      map[string]string // command-line -D
	Features     map[string]bool   // --feature
	IncludePaths []string          // search paths for .def files
	Debug        bool
	Platform     string
	Arch         string
	Diag         *diag.List
}

// ParseDefineFlag splits a -D argument of the form NAME or NAME=value.
func ParseDefineFlag(s string) (name, value string) {
	s = xm.Trim(s)
	if s == "" {
		return "", ""
	}
	if i := strings.IndexByte(s, '='); i >= 0 {
		return xm.Trim(s[:i]), s[i+1:]
	}
	return s, ""
}

func isSystemDefName(name string) bool {
	return xm.IsIn(name, "__XMCPP__", "__VERSION__", "__DEBUG__", "__PLATFORM__", "__ARCH__")
}

// Processor holds active compile-time definitions.
type Processor struct {
	Opts    Options
	defs    map[string]Value
	Diag    *diag.List
	imports map[string]bool
	order   []string
}

// New creates a Processor populated with system and -D definitions.
func New(opts Options) *Processor {
	if opts.Defines == nil {
		opts.Defines = map[string]string{}
	}
	if opts.Features == nil {
		opts.Features = map[string]bool{}
	}
	p := &Processor{Opts: opts, defs: map[string]Value{}, imports: map[string]bool{}, Diag: opts.Diag}
	p.initSystem()
	p.applyCLIDefines()
	return p
}

func hostPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return runtime.GOOS
	}
}

func hostArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	case "386":
		return "x86"
	default:
		return runtime.GOARCH
	}
}

func (p *Processor) initSystem() {
	plat := p.Opts.Platform
	if plat == "" {
		plat = hostPlatform()
	}
	arch := p.Opts.Arch
	if arch == "" {
		arch = hostArch()
	}
	set := func(name string, v Value) {
		v.Priority = PriSystem
		v.Defined = true
		p.defs[name] = v
	}
	set("__XMCPP__", Value{Kind: KindInt, Int: 1})
	set("__VERSION__", Value{Kind: KindInt, Int: VersionCode})
	set("__PLATFORM__", Value{Kind: KindString, Str: plat})
	set("__ARCH__", Value{Kind: KindString, Str: arch})
	if p.Opts.Debug {
		set("__DEBUG__", Value{Kind: KindInt, Int: 1})
	}
}

func (p *Processor) applyCLIDefines() {
	for _, name := range sortedKeys(p.Opts.Defines) {
		if name == "" {
			continue
		}
		if isSystemDefName(name) {
			if p.Diag != nil {
				p.Diag.Errorf("", 0, 0, "cannot redefine system definition %q from command line", name)
			}
			continue
		}
		val := p.parseDefineValue(p.Opts.Defines[name])
		val.Priority = PriCLI
		val.Defined = true
		p.defs[name] = val
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	xm.ArraySort(keys)
	return keys
}

// HasFeature reports whether a feature flag was enabled via --feature.
func (p *Processor) HasFeature(name string) bool {
	return p.Opts.Features[name]
}

// Features returns a copy of enabled feature names.
func (p *Processor) Features() map[string]bool {
	out := make(map[string]bool, len(p.Opts.Features))
	for k, v := range p.Opts.Features {
		out[k] = v
	}
	return out
}

// Defs returns a snapshot of active definitions.
func (p *Processor) Defs() map[string]Value {
	out := make(map[string]Value, len(p.defs))
	for k, v := range p.defs {
		out[k] = v
	}
	return out
}

// IsDefined reports whether name currently has a definition.
func (p *Processor) IsDefined(name string) bool {
	_, ok := p.defs[name]
	return ok
}

func (p *Processor) parseDefineValue(raw string) Value {
	s := xm.Trim(raw)
	if s == "" {
		return Value{Kind: KindInt, Int: 1}
	}
	return parseLiteralValue(s)
}

func parseLiteralValue(s string) Value {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		unq, err := unquote(s)
		if err == nil {
			return Value{Kind: KindString, Str: unq}
		}
		return Value{Kind: KindString, Str: s[1 : len(s)-1]}
	}
	switch s {
	case "true":
		return Value{Kind: KindBool, Bool: true}
	case "false":
		return Value{Kind: KindBool, Bool: false}
	}
	clean := strings.ReplaceAll(s, "_", "")
	if n, ok := parseIntAuto(clean); ok {
		return Value{Kind: KindInt, Int: n}
	}
	return Value{Kind: KindString, Str: s}
}

func parseIntAuto(s string) (int64, bool) {
	s = xm.Trim(s)
	if s == "" {
		return 0, false
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		s = s[1:]
	}
	base := 10
	digits := s
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		base, digits = 16, s[2:]
	} else if len(s) > 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		base, digits = 2, s[2:]
	} else if len(s) > 2 && s[0] == '0' && (s[1] == 'o' || s[1] == 'O') {
		base, digits = 8, s[2:]
	}
	if digits == "" {
		return 0, false
	}
	var n int64
	for _, c := range digits {
		var d int64
		switch {
		case c >= '0' && c <= '9':
			d = int64(c - '0')
		case c >= 'a' && c <= 'f':
			d = int64(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = int64(c-'A') + 10
		default:
			return 0, false
		}
		if d >= int64(base) {
			return 0, false
		}
		n = n*int64(base) + d
	}
	if neg {
		n = -n
	}
	return n, true
}

func unquote(s string) (string, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s, nil
	}
	var b strings.Builder
	body := s[1 : len(s)-1]
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' || i+1 >= len(body) {
			b.WriteByte(c)
			continue
		}
		i++
		switch body[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case '0':
			b.WriteByte(0)
		default:
			b.WriteByte('\\')
			b.WriteByte(body[i])
		}
	}
	return b.String(), nil
}

// Input is a source text plus path.
type Input struct {
	Path string
	Src  string
}

// Result is preprocessed source with line numbers preserved.
type Result struct {
	Src  string
	Diag *diag.List
}

// Process preprocesses one source file. Conditional branches that are false,
// directive lines, and #define/#const/#import lines are blanked out while
// preserving line and column positions of the remaining code.
func (p *Processor) Process(in Input) Result {
	if p.Diag == nil {
		p.Diag = &diag.List{}
	}
	// Working state for this file: starts with system/CLI/global #const and
	// imported .def values. Source #define values live only in this state.
	state := make(map[string]Value, len(p.defs))
	for k, v := range p.defs {
		if v.Priority == PriSource {
			continue
		}
		state[k] = v
	}
	lines := splitLinesKeepContent(in.Src)
	var out strings.Builder
	var frames []condFrame
	active := true
	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := xm.Trim(line)
		if strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "#!") {
			p.handleDirective(in.Path, lineNo, trimmed, &frames, &active, state)
			out.WriteString("\n")
			continue
		}
		cur := true
		if len(frames) > 0 {
			cur = frames[len(frames)-1].active
		}
		if cur {
			out.WriteString(stripCommentsPreserve(line))
		}
		out.WriteString("\n")
	}
	if len(frames) > 0 {
		top := frames[len(frames)-1]
		p.Diag.Errorf(in.Path, top.line, 1, "unterminated conditional directive (missing #endif)")
	}
	return Result{Src: p.expandFeatureCalls(in.Path, out.String()), Diag: p.Diag}
}

type condFrame struct {
	parentActive bool
	active       bool
	branchTaken  bool
	seenElse     bool
	line         int
}

func splitLinesKeepContent(src string) []string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	return strings.Split(src, "\n")
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func readIdent(s string, i int) (string, int) {
	start := i
	for i < len(s) && isIdentPart(s[i]) {
		i++
	}
	return s[start:i], i
}

// readIdentRest returns the identifier at the start of s and the remaining text.
func readIdentRest(s string) (string, string) {
	name, end := readIdent(s, 0)
	return name, s[end:]
}

// stripDirectiveComment removes a trailing // comment outside string literals.
func stripDirectiveComment(s string) string {
	inStr := byte(0)
	esc := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inStr = c
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			return xm.Trim(s[:i])
		}
	}
	return xm.Trim(s)
}

func splitWord(s string) (string, string) {
	i := 0
	for i < len(s) && (isIdentPart(s[i]) || s[i] == '-') {
		i++
	}
	return s[:i], s[i:]
}

func (p *Processor) handleDirective(path string, lineNo int, text string, frames *[]condFrame, active *bool, state map[string]Value) {
	body := strings.TrimSpace(text[1:])
	if body == "" {
		return
	}
	kw, rest := splitWord(body)
	rest = xm.Trim(rest)
	curActive := true
	if len(*frames) > 0 {
		curActive = (*frames)[len(*frames)-1].active
	}
	switch kw {
	case "ifdef", "ifndef":
		name, _ := readIdentRest(rest)
		if name == "" {
			p.Diag.Errorf(path, lineNo, 1, "expected identifier after #%s", kw)
		}
		cond := state[name].Defined
		if kw == "ifndef" {
			cond = !cond
		}
		*frames = append(*frames, condFrame{parentActive: curActive, active: curActive && cond, branchTaken: cond, line: lineNo})
		*active = curActive && cond
	case "if":
		if !curActive {
			*frames = append(*frames, condFrame{parentActive: false, active: false, branchTaken: true, line: lineNo})
			*active = false
			return
		}
		cond, ok := p.evalCondition(path, lineNo, rest, state)
		if !ok {
			cond = false
		}
		*frames = append(*frames, condFrame{parentActive: curActive, active: cond, branchTaken: cond, line: lineNo})
		*active = cond
	case "elif":
		if len(*frames) == 0 {
			p.Diag.Errorf(path, lineNo, 1, "#elif without matching #if")
			return
		}
		f := &(*frames)[len(*frames)-1]
		if f.seenElse {
			p.Diag.Errorf(path, lineNo, 1, "#elif after #else")
			return
		}
		if !f.parentActive || f.branchTaken {
			f.active = false
			*active = false
			return
		}
		cond, ok := p.evalCondition(path, lineNo, rest, state)
		if !ok {
			cond = false
		}
		f.active = cond
		if cond {
			f.branchTaken = true
		}
		*active = cond
	case "else":
		if len(*frames) == 0 {
			p.Diag.Errorf(path, lineNo, 1, "#else without matching #if")
			return
		}
		f := &(*frames)[len(*frames)-1]
		if f.seenElse {
			p.Diag.Errorf(path, lineNo, 1, "duplicate #else")
			return
		}
		f.seenElse = true
		f.active = f.parentActive && !f.branchTaken
		if f.active {
			f.branchTaken = true
		}
		*active = f.active
	case "endif":
		if len(*frames) == 0 {
			p.Diag.Errorf(path, lineNo, 1, "#endif without matching #if")
			return
		}
		*frames = (*frames)[:len(*frames)-1]
		if len(*frames) > 0 {
			*active = (*frames)[len(*frames)-1].active
		} else {
			*active = true
		}
	case "define", "const":
		if !curActive {
			return
		}
		p.defineDirective(path, lineNo, kw, rest, state)
	case "import":
		if !curActive {
			return
		}
		p.importDirective(path, lineNo, rest, state)
	default:
		if curActive {
			p.Diag.Errorf(path, lineNo, 1, "unknown preprocessor directive #%s (macros are not supported)", kw)
		}
	}
}

func (p *Processor) defineDirective(path string, lineNo int, kw, rest string, state map[string]Value) {
	rest = stripDirectiveComment(rest)
	name, after := readIdentRest(rest)
	if name == "" {
		p.Diag.Errorf(path, lineNo, 1, "expected identifier in #%s", kw)
		return
	}
	afterTrim := strings.TrimLeft(after, " \t")
	if strings.HasPrefix(afterTrim, "(") {
		p.Diag.Errorf(path, lineNo, 1, "parameterized macros are not supported: #%s %s(...)", kw, name)
		return
	}
	if xm.IsIn(name, "__LINE__", "__FUNC__", "__CLASS__", "__FILE__") {
		p.Diag.Errorf(path, lineNo, 1, "cannot redefine compile-time special value %q", name)
		return
	}
	if isSystemDefName(name) {
		p.Diag.Errorf(path, lineNo, 1, "cannot override system definition %q", name)
		return
	}
	val := p.parseDefineValue(xm.Trim(after))
	existing, exists := state[name]
	if kw == "const" {
		if exists && existing.Priority == PriConst {
			p.Diag.Errorf(path, lineNo, 1, "cannot redefine #const %q", name)
			return
		}
		// #const outranks -D, .def imports and source #define.
		val.Priority = PriConst
		val.Defined = true
		state[name] = val
		p.defs[name] = val
		return
	}
	if exists {
		if existing.Priority == PriConst {
			p.Diag.Errorf(path, lineNo, 1, "cannot redefine #const %q", name)
			return
		}
		if existing.Priority <= PriDefFile {
			// CLI and imported .def definitions outrank source #define.
			return
		}
	}
	val.Priority = PriSource
	val.Defined = true
	state[name] = val
}

func (p *Processor) importDirective(path string, lineNo int, rest string, state map[string]Value) {
	rest = stripDirectiveComment(rest)
	if len(rest) < 2 || rest[0] != '"' {
		p.Diag.Errorf(path, lineNo, 1, "#import expects a quoted .def file path")
		return
	}
	end := strings.IndexByte(rest[1:], '"')
	if end < 0 {
		p.Diag.Errorf(path, lineNo, 1, "unterminated string in #import")
		return
	}
	rel := rest[1 : 1+end]
	if filepath.Ext(rel) != ".def" {
		p.Diag.Errorf(path, lineNo, 1, "#import only accepts .def files, got %q", rel)
		return
	}
	full, ok := p.findDefFile(path, rel)
	if !ok {
		p.Diag.Errorf(path, lineNo, 1, "cannot find def file %q", rel)
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		p.Diag.Errorf(path, lineNo, 1, "cannot read def file %q: %v", rel, err)
		return
	}
	p.importDefFile(full, string(data), []string{full}, state)
	if !p.imports[full] {
		p.order = append(p.order, full)
	}
	p.imports[full] = true
}

func (p *Processor) importDefFile(full, src string, stack []string, state map[string]Value) {
	// Parse the def file into `state` (shared with the including file) using
	// def-file priority. Imports inside def files recurse.
	lines := splitLinesKeepContent(src)
	var frames []condFrame
	active := true
	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := xm.Trim(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		body := strings.TrimSpace(trimmed[1:])
		kw, rest := splitWord(body)
		rest = stripDirectiveComment(xm.Trim(rest))
		curActive := true
		if len(frames) > 0 {
			curActive = frames[len(frames)-1].active
		}
		switch kw {
		case "ifdef", "ifndef":
			name, _ := readIdentRest(rest)
			cond := state[name].Defined
			if kw == "ifndef" {
				cond = !cond
			}
			frames = append(frames, condFrame{parentActive: curActive, active: curActive && cond, branchTaken: cond, line: lineNo})
			active = curActive && cond
		case "if":
			if !curActive {
				frames = append(frames, condFrame{parentActive: false, active: false, branchTaken: true, line: lineNo})
				active = false
				continue
			}
			cond, ok := evalCondWith(state, p.Opts.Features, rest)
			if !ok {
				p.Diag.Errorf(full, lineNo, 1, "invalid #if expression: %s", rest)
			}
			frames = append(frames, condFrame{parentActive: curActive, active: cond, branchTaken: cond, line: lineNo})
			active = cond
		case "elif":
			if len(frames) == 0 || frames[len(frames)-1].seenElse {
				p.Diag.Errorf(full, lineNo, 1, "#elif without matching #if")
				continue
			}
			f := &frames[len(frames)-1]
			if !f.parentActive || f.branchTaken {
				f.active = false
				active = false
				continue
			}
			cond, _ := evalCondWith(state, p.Opts.Features, rest)
			f.active = cond
			if cond {
				f.branchTaken = true
			}
			active = cond
		case "else":
			if len(frames) == 0 {
				p.Diag.Errorf(full, lineNo, 1, "#else without matching #if")
				continue
			}
			f := &frames[len(frames)-1]
			f.seenElse = true
			f.active = f.parentActive && !f.branchTaken
			if f.active {
				f.branchTaken = true
			}
			active = f.active
		case "endif":
			if len(frames) == 0 {
				p.Diag.Errorf(full, lineNo, 1, "#endif without matching #if")
				continue
			}
			frames = frames[:len(frames)-1]
			if len(frames) > 0 {
				active = frames[len(frames)-1].active
			} else {
				active = true
			}
		case "define", "const":
			if !curActive {
				continue
			}
			name, after := readIdentRest(rest)
			if name == "" {
				p.Diag.Errorf(full, lineNo, 1, "expected identifier in #%s", kw)
				continue
			}
			if strings.HasPrefix(strings.TrimLeft(after, " \t"), "(") {
				p.Diag.Errorf(full, lineNo, 1, "parameterized macros are not supported")
				continue
			}
			if isSystemDefName(name) || xm.IsIn(name, "__LINE__", "__FUNC__", "__CLASS__", "__FILE__") {
				p.Diag.Errorf(full, lineNo, 1, "cannot override system definition %q", name)
				continue
			}
			val := p.parseDefineValue(xm.Trim(after))
			existing, exists := state[name]
			if kw == "const" {
				if exists && existing.Priority <= PriConst {
					p.Diag.Errorf(full, lineNo, 1, "cannot redefine %q", name)
					continue
				}
				val.Priority = PriConst
				val.Defined = true
				state[name] = val
				p.defs[name] = val
				continue
			}
			if exists && existing.Priority <= PriCLI {
				// Higher priority (system/#const/CLI) wins.
				continue
			}
			val.Priority = PriDefFile
			val.Defined = true
			state[name] = val
			p.defs[name] = val
		case "import":
			if !curActive {
				continue
			}
			if len(rest) < 2 || rest[0] != '"' {
				p.Diag.Errorf(full, lineNo, 1, "#import expects a quoted .def file path")
				continue
			}
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				p.Diag.Errorf(full, lineNo, 1, "unterminated string in #import")
				continue
			}
			rel := rest[1 : 1+end]
			sub, ok := p.findDefFile(full, rel)
			if !ok {
				p.Diag.Errorf(full, lineNo, 1, "cannot find def file %q", rel)
				continue
			}
			cyclic := false
			for _, s := range stack {
				if s == sub {
					cyclic = true
					break
				}
			}
			if cyclic {
				p.Diag.Errorf(full, lineNo, 1, "cyclic #import of %q", rel)
				continue
			}
			data, err := os.ReadFile(sub)
			if err != nil {
				p.Diag.Errorf(full, lineNo, 1, "cannot read def file %q: %v", rel, err)
				continue
			}
			p.importDefFile(sub, string(data), append(stack, sub), state)
		default:
			if curActive {
				p.Diag.Errorf(full, lineNo, 1, "unknown directive #%s in def file", kw)
			}
		}
	}
	_ = active
}

func (p *Processor) findDefFile(from, rel string) (string, bool) {
	var candidates []string
	if filepath.IsAbs(rel) {
		candidates = append(candidates, rel)
	} else {
		candidates = append(candidates, filepath.Join(filepath.Dir(from), rel))
		for _, inc := range p.Opts.IncludePaths {
			candidates = append(candidates, filepath.Join(inc, rel))
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, true
			}
			return c, true
		}
	}
	return "", false
}

func (p *Processor) evalCondition(path string, lineNo int, expr string, defs map[string]Value) (bool, bool) {
	val, ok := evalCondWith(defs, p.Opts.Features, expr)
	if !ok {
		p.Diag.Errorf(path, lineNo, 1, "invalid #if expression: %s", expr)
	}
	return val, ok
}

// evalCondWith evaluates a condition in the given definitions map.
func evalCondWith(defs map[string]Value, features map[string]bool, expr string) (bool, bool) {
	toks, err := lexCond(expr)
	if err != nil {
		return false, false
	}
	if features == nil {
		features = map[string]bool{}
	}
	ep := &condParser{toks: toks, defs: defs, features: features}
	v, err := ep.parseOr()
	if err != nil {
		return false, false
	}
	if ep.pos != len(ep.toks) {
		return false, false
	}
	return v.AsBool(), true
}

type condTok struct {
	kind string // num, str, ident, op, lparen, rparen, comma
	val  Value
	text string
}

func lexCond(s string) ([]condTok, error) {
	var out []condTok
	i := 0
	for i < len(s) {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		if c == '"' {
			j := i + 1
			esc := false
			for j < len(s) {
				if esc {
					esc = false
					j++
					continue
				}
				if s[j] == '\\' {
					esc = true
					j++
					continue
				}
				if s[j] == '"' {
					break
				}
				j++
			}
			if j >= len(s) {
				return nil, errCond("unterminated string")
			}
			str, _ := unquote(s[i : j+1])
			out = append(out, condTok{kind: "str", val: Value{Kind: KindString, Str: str, Defined: true}})
			i = j + 1
			continue
		}
		if isIdentStart(c) {
			j := i
			for j < len(s) && isIdentPart(s[j]) {
				j++
			}
			out = append(out, condTok{kind: "ident", text: s[i:j]})
			i = j
			continue
		}
		if c >= '0' && c <= '9' {
			j := i
			for j < len(s) && isIdentPart(s[j]) {
				j++
			}
			n, ok := parseIntAuto(s[i:j])
			if !ok {
				return nil, errCond("bad number")
			}
			out = append(out, condTok{kind: "num", val: Value{Kind: KindInt, Int: n, Defined: true}})
			i = j
			continue
		}
		two := ""
		if i+1 < len(s) {
			two = s[i : i+2]
		}
		switch two {
		case "==", "!=", "<=", ">=", "&&", "||":
			out = append(out, condTok{kind: "op", text: two})
			i += 2
			continue
		}
		switch c {
		case '!', '+', '-', '*', '/', '%', '<', '>':
			out = append(out, condTok{kind: "op", text: string(c)})
		case '(':
			out = append(out, condTok{kind: "lparen", text: "("})
		case ')':
			out = append(out, condTok{kind: "rparen", text: ")"})
		case ',':
			out = append(out, condTok{kind: "comma", text: ","})
		default:
			return nil, errCond("unexpected character")
		}
		i++
	}
	return out, nil
}

type condErr string

func (e condErr) Error() string { return string(e) }

func errCond(s string) error { return condErr(s) }

type condParser struct {
	toks     []condTok
	pos      int
	defs     map[string]Value
	features map[string]bool
}

func (p *condParser) peek() *condTok {
	if p.pos >= len(p.toks) {
		return nil
	}
	return &p.toks[p.pos]
}

func (p *condParser) next() *condTok {
	t := p.peek()
	if t != nil {
		p.pos++
	}
	return t
}

func (p *condParser) parseOr() (Value, error) {
	l, err := p.parseAnd()
	if err != nil {
		return Value{}, err
	}
	for {
		t := p.peek()
		if t == nil || t.kind != "op" || t.text != "||" {
			return l, nil
		}
		p.next()
		r, err := p.parseAnd()
		if err != nil {
			return Value{}, err
		}
		l = Value{Kind: KindBool, Bool: l.AsBool() || r.AsBool(), Defined: true}
	}
}

func (p *condParser) parseAnd() (Value, error) {
	l, err := p.parseCmp()
	if err != nil {
		return Value{}, err
	}
	for {
		t := p.peek()
		if t == nil || t.kind != "op" || t.text != "&&" {
			return l, nil
		}
		p.next()
		r, err := p.parseCmp()
		if err != nil {
			return Value{}, err
		}
		l = Value{Kind: KindBool, Bool: l.AsBool() && r.AsBool(), Defined: true}
	}
}

func (p *condParser) parseCmp() (Value, error) {
	l, err := p.parseAdd()
	if err != nil {
		return Value{}, err
	}
	for {
		t := p.peek()
		if t == nil || t.kind != "op" || !xm.IsIn(t.text, "==", "!=", "<", "<=", ">", ">=") {
			return l, nil
		}
		p.next()
		r, err := p.parseAdd()
		if err != nil {
			return Value{}, err
		}
		var res bool
		if l.Kind == KindString || r.Kind == KindString {
			a, b := l.Str, r.Str
			if l.Kind != KindString {
				a = xm.I(l.AsInt())
			}
			if r.Kind != KindString {
				b = xm.I(r.AsInt())
			}
			res = cmpResult(t.text, xm.Cmp(a, b))
		} else {
			res = cmpResult(t.text, xm.Cmp(l.AsInt(), r.AsInt()))
		}
		l = Value{Kind: KindBool, Bool: res, Defined: true}
	}
}

func cmpResult(op string, c int) bool {
	switch op {
	case "==":
		return c == 0
	case "!=":
		return c != 0
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	}
	return false
}

func (p *condParser) parseAdd() (Value, error) {
	l, err := p.parseMul()
	if err != nil {
		return Value{}, err
	}
	for {
		t := p.peek()
		if t == nil || t.kind != "op" || !xm.IsIn(t.text, "+", "-") {
			return l, nil
		}
		p.next()
		r, err := p.parseMul()
		if err != nil {
			return Value{}, err
		}
		if l.Kind == KindString && t.text == "+" {
			l = Value{Kind: KindString, Str: xm.StringCat(l.Str, r.Str), Defined: true}
			continue
		}
		if t.text == "+" {
			l = Value{Kind: KindInt, Int: l.AsInt() + r.AsInt(), Defined: true}
		} else {
			l = Value{Kind: KindInt, Int: l.AsInt() - r.AsInt(), Defined: true}
		}
	}
}

func (p *condParser) parseMul() (Value, error) {
	l, err := p.parseUnary()
	if err != nil {
		return Value{}, err
	}
	for {
		t := p.peek()
		if t == nil || t.kind != "op" || !xm.IsIn(t.text, "*", "/", "%") {
			return l, nil
		}
		p.next()
		r, err := p.parseUnary()
		if err != nil {
			return Value{}, err
		}
		b := r.AsInt()
		if (t.text == "/" || t.text == "%") && b == 0 {
			return Value{}, errCond("division by zero in #if")
		}
		switch t.text {
		case "*":
			l = Value{Kind: KindInt, Int: l.AsInt() * b, Defined: true}
		case "/":
			l = Value{Kind: KindInt, Int: l.AsInt() / b, Defined: true}
		case "%":
			l = Value{Kind: KindInt, Int: l.AsInt() % b, Defined: true}
		}
	}
}

func (p *condParser) parseUnary() (Value, error) {
	t := p.peek()
	if t != nil && t.kind == "op" {
		switch t.text {
		case "!":
			p.next()
			v, err := p.parseUnary()
			if err != nil {
				return Value{}, err
			}
			return Value{Kind: KindBool, Bool: !v.AsBool(), Defined: true}, nil
		case "-":
			p.next()
			v, err := p.parseUnary()
			if err != nil {
				return Value{}, err
			}
			return Value{Kind: KindInt, Int: -v.AsInt(), Defined: true}, nil
		case "+":
			p.next()
			return p.parseUnary()
		}
	}
	return p.parsePrimary()
}

func (p *condParser) parsePrimary() (Value, error) {
	t := p.next()
	if t == nil {
		return Value{}, errCond("unexpected end of expression")
	}
	switch t.kind {
	case "num", "str":
		return t.val, nil
	case "lparen":
		v, err := p.parseOr()
		if err != nil {
			return Value{}, err
		}
		if r := p.next(); r == nil || r.kind != "rparen" {
			return Value{}, errCond("missing )")
		}
		return v, nil
	case "ident":
		if t.text == "defined" {
			if lp := p.next(); lp == nil || (lp.kind != "lparen" && lp.kind != "ident") {
				return Value{}, errCond("defined expects (")
			}
			// Support both defined(NAME) and defined NAME.
			var name string
			if p.toks[p.pos-1].kind == "lparen" {
				nt := p.next()
				if nt == nil || nt.kind != "ident" {
					return Value{}, errCond("defined expects identifier")
				}
				name = nt.text
				if rp := p.next(); rp == nil || rp.kind != "rparen" {
					return Value{}, errCond("defined expects )")
				}
			} else {
				name = p.toks[p.pos-1].text
			}
			return Value{Kind: KindBool, Bool: p.defs[name].Defined, Defined: true}, nil
		}
		if t.text == "true" {
			return Value{Kind: KindBool, Bool: true, Defined: true}, nil
		}
		if t.text == "false" {
			return Value{Kind: KindBool, Bool: false, Defined: true}, nil
		}
		if t.text == "feature" {
			return p.parseFeatureCall()
		}
		if def, ok := p.defs[t.text]; ok {
			return def, nil
		}
		return Value{Kind: KindInt, Int: 0, Defined: true}, nil
	}
	return Value{}, errCond("unexpected token")
}

func (p *condParser) parseFeatureCall() (Value, error) {
	if lp := p.next(); lp == nil || lp.kind != "lparen" {
		return Value{}, errCond("feature expects (")
	}
	nameTok := p.next()
	if nameTok == nil || nameTok.kind != "str" {
		return Value{}, errCond("feature() expects a string literal")
	}
	if rp := p.next(); rp == nil || rp.kind != "rparen" {
		return Value{}, errCond("feature expects )")
	}
	return Value{Kind: KindBool, Bool: p.features[nameTok.val.Str], Defined: true}, nil
}

// expandFeatureCalls replaces feature("name") with true/false while preserving
// line/column positions. The intrinsic is compile-time and independent of -D.
func (p *Processor) expandFeatureCalls(path, src string) string {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	line, col := 1, 1
	advance := func(n int) {
		for k := 0; k < n && i+k < len(src); k++ {
			if src[i+k] == '\n' {
				line++
				col = 1
			} else {
				col++
			}
		}
		i += n
	}
	writeRaw := func(n int) {
		b.WriteString(src[i : i+n])
		advance(n)
	}
	for i < len(src) {
		c := src[i]
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			writeRaw(j - i)
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			j := i + 2
			for j+1 < len(src) && !(src[j] == '*' && src[j+1] == '/') {
				j++
			}
			if j+1 < len(src) {
				j += 2
			} else {
				j = len(src)
			}
			writeRaw(j - i)
			continue
		}
		if c == '"' || c == '\'' {
			j := i + 1
			esc := false
			for j < len(src) {
				if esc {
					esc = false
					j++
					continue
				}
				if src[j] == '\\' {
					esc = true
					j++
					continue
				}
				if src[j] == c {
					j++
					break
				}
				if src[j] == '\n' && c == '\'' {
					break
				}
				j++
			}
			writeRaw(j - i)
			continue
		}
		if c == '`' {
			// Skip template-string text; interpolations are unusual for feature().
			j := i + 1
			esc := false
			depth := 0
			for j < len(src) {
				if esc {
					esc = false
					j++
					continue
				}
				if src[j] == '\\' && depth == 0 {
					esc = true
					j++
					continue
				}
				if depth == 0 && src[j] == '`' {
					j++
					break
				}
				if src[j] == '$' && j+1 < len(src) && src[j+1] == '{' {
					depth++
					j += 2
					continue
				}
				if depth > 0 && src[j] == '{' {
					depth++
				} else if depth > 0 && src[j] == '}' {
					depth--
				}
				j++
			}
			writeRaw(j - i)
			continue
		}
		if isIdentStart(c) {
			name, end := readIdent(src, i)
			if name == "feature" {
				if repl, n, ok := p.tryFeatureCall(path, line, col, src, i, end); ok {
					b.WriteString(repl)
					advance(n)
					continue
				}
			}
			writeRaw(end - i)
			continue
		}
		writeRaw(1)
	}
	return b.String()
}

func (p *Processor) tryFeatureCall(path string, line, col int, src string, start, identEnd int) (string, int, bool) {
	j := identEnd
	for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
		j++
	}
	if j >= len(src) || src[j] != '(' {
		return "", 0, false
	}
	j++
	for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
		j++
	}
	if j >= len(src) || src[j] != '"' {
		if p.Diag != nil {
			p.Diag.Errorf(path, line, col, "feature() expects a string literal")
		}
		return "", 0, false
	}
	strStart := j
	j++
	esc := false
	for j < len(src) {
		if esc {
			esc = false
			j++
			continue
		}
		if src[j] == '\\' {
			esc = true
			j++
			continue
		}
		if src[j] == '"' {
			j++
			break
		}
		j++
	}
	name, err := unquote(src[strStart:j])
	if err != nil {
		name = src[strStart+1 : j-1]
	}
	for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
		j++
	}
	if j >= len(src) || src[j] != ')' {
		if p.Diag != nil {
			p.Diag.Errorf(path, line, col, "feature() expects a closing ')'")
		}
		return "", 0, false
	}
	j++
	repl := "false"
	if p.HasFeature(name) {
		repl = "true"
	}
	origLen := j - start
	if len(repl) < origLen {
		repl += strings.Repeat(" ", origLen-len(repl))
	}
	return repl, origLen, true
}

// stripCommentsPreserve replaces // comments with spaces while preserving
// string literals and column alignment. Block comments are left to the lexer
// so multi-line comments remain intact.
func stripCommentsPreserve(line string) string {
	var b strings.Builder
	inStr := byte(0)
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inStr != 0 {
			b.WriteByte(c)
			if esc {
				esc = false
				continue
			}
			if c == '\\' {
				esc = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			inStr = c
			b.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(line) && line[i+1] == '/' {
			for j := i; j < len(line); j++ {
				b.WriteByte(' ')
			}
			break
		}
		b.WriteByte(c)
	}
	return b.String()
}
