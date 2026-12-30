// Package loader resolves xmcpp modules to source files, preprocesses them,
// parses them into ASTs and detects circular imports.
package loader

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/parser"
	"github.com/xmcpp/xmcpp/compiler/preprocess"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Options controls module resolution.
type Options struct {
	SearchPaths      []string // extra module search paths
	IncludePaths     []string // extra .def search paths
	StdlibRoot       string   // root containing std/ and internal/ (default langlib)
	PreprocessOpts   preprocess.Options
	ProjectRoot      string // base for lib/ auto search
	WarningsAsErrors bool
}

// Module is a loaded and parsed module.
type Module struct {
	Path      string // absolute source path
	Name      string // logical module name (e.g. std.io or file stem)
	Dir       string
	Src       string // preprocessed source
	File      *ast.File
	Imports   []*Module
	ImportMap []ImportBinding
	IsStdlib  bool
	IsEntry   bool
	Key       string
	// module-level preprocessor snapshot: definitions active after processing
	Defs     map[string]preprocess.Value
	Features map[string]bool
}

// PreludeSpec is the standard module whose print helpers are prelude names.
const PreludeSpec = "std.io"

// PreludeNames lists names visible without an explicit import.
var PreludeNames = []string{"print", "println", "eprintln"}

// ImportBinding records how an import is visible in a module.
type ImportBinding struct {
	Decl   *ast.ImportDecl
	Target *Module
}

// Loader loads modules and their transitive imports.
type Loader struct {
	Opts         Options
	Diag         *diag.List
	Proc         *preprocess.Processor
	byPath       map[string]*Module
	byName       map[string]*Module
	loading      []string
	Order        []*Module // dependency order (dependencies before importers)
	Entries      []*Module
	Prelude      *Module
	preludeTried bool
}

// New creates a Loader.
func New(opts Options, list *diag.List) *Loader {
	if list == nil {
		list = &diag.List{}
	}
	if opts.StdlibRoot == "" {
		opts.StdlibRoot = findStdlibRoot()
	}
	if opts.ProjectRoot == "" {
		if wd, err := os.Getwd(); err == nil {
			opts.ProjectRoot = wd
		}
	}
	pp := preprocess.Options{
		Defines:      opts.PreprocessOpts.Defines,
		Features:     opts.PreprocessOpts.Features,
		IncludePaths: opts.IncludePaths,
		Debug:        opts.PreprocessOpts.Debug,
		Platform:     opts.PreprocessOpts.Platform,
		Arch:         opts.PreprocessOpts.Arch,
		Diag:         list,
	}
	// Default include paths include the working directory and project root.
	if len(pp.IncludePaths) == 0 {
		pp.IncludePaths = []string{opts.ProjectRoot}
	}
	return &Loader{
		Opts:   opts,
		Diag:   list,
		Proc:   preprocess.New(pp),
		byPath: map[string]*Module{},
		byName: map[string]*Module{},
	}
}

// findStdlibRoot locates the langlib directory relative to the executable or
// the source tree.
func findStdlibRoot() string {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "langlib"),
			filepath.Join(dir, "..", "langlib"),
			filepath.Join(dir, "..", "..", "langlib"),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		d := wd
		for i := 0; i < 6; i++ {
			candidates = append(candidates, filepath.Join(d, "langlib"))
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(filepath.Join(c, "std")); err == nil && st.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	// Go module root fallback via runtime.Caller is handled by cmd package
	// setting StdlibRoot explicitly; return relative default.
	return "langlib"
}

// LoadEntry loads the main entry file and its dependencies.
func (l *Loader) LoadEntry(path string) *Module {
	m := l.loadPath(path, true)
	if m != nil {
		m.IsEntry = true
		l.Entries = append(l.Entries, m)
	}
	return m
}

func (l *Loader) resolveImport(from *Module, spec string) (string, string, bool, error) {
	// Returns path, canonical module name, isStdlib, err.
	spec = xm.Trim(spec)
	if spec == "" {
		return "", "", false, errText("empty import path")
	}
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		var base string
		if from != nil {
			base = from.Dir
		} else {
			base = l.Opts.ProjectRoot
		}
		p := filepath.Clean(filepath.Join(base, spec))
		if filepath.Ext(p) == "" {
			p += ".xmcpp"
		}
		return p, "", false, nil
	}
	if strings.HasPrefix(spec, "std.") || spec == "std" {
		rel := strings.ReplaceAll(spec, ".", string(filepath.Separator))
		p := filepath.Join(l.Opts.StdlibRoot, rel+".xmcpp")
		return p, spec, true, nil
	}
	if strings.HasPrefix(spec, "lib/") {
		p := filepath.Join(l.Opts.ProjectRoot, spec)
		if filepath.Ext(p) == "" {
			p += ".xmcpp"
		}
		return p, spec, false, nil
	}
	// Search paths for module names; dots become path separators when a direct
	// file match is not found.
	var dirs []string
	if from != nil {
		dirs = append(dirs, from.Dir)
	}
	if l.Opts.ProjectRoot != "" {
		dirs = append(dirs, filepath.Join(l.Opts.ProjectRoot, "lib"), l.Opts.ProjectRoot)
	}
	dirs = append(dirs, l.Opts.SearchPaths...)
	if l.Opts.StdlibRoot != "" {
		dirs = append(dirs, l.Opts.StdlibRoot)
	}
	namePath := strings.ReplaceAll(spec, ".", string(filepath.Separator))
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, cand := range []string{
			filepath.Join(d, spec+".xmcpp"),
			filepath.Join(d, namePath+".xmcpp"),
			filepath.Join(d, spec, "index.xmcpp"),
		} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				isStd := false
				if l.Opts.StdlibRoot != "" && strings.HasPrefix(absClean(cand), absClean(l.Opts.StdlibRoot)+string(filepath.Separator)) {
					isStd = strings.HasPrefix(spec, "std.") || strings.HasPrefix(namePath, "std"+string(filepath.Separator))
				}
				return cand, spec, isStd || strings.HasPrefix(spec, "std."), nil
			}
		}
	}
	return "", "", false, errText("module not found: " + spec)
}

type errText string

func (e errText) Error() string { return string(e) }

func absClean(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func (l *Loader) loadPath(path string, isEntry bool) *Module {
	// Search fallback with .xmcpp extension.
	if _, err := os.Stat(path); err != nil && filepath.Ext(path) == "" {
		if _, err2 := os.Stat(path + ".xmcpp"); err2 == nil {
			path += ".xmcpp"
		}
	}
	abs := absClean(path)
	if m, ok := l.byPath[abs]; ok {
		return m
	}
	for _, inProgress := range l.loading {
		if inProgress == abs {
			chain := append(append([]string{}, l.loading...), abs)
			l.Diag.Errorf(abs, 0, 0, "circular import detected: %s", strings.Join(shortPaths(chain), " -> "))
			return nil
		}
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		l.Diag.Errorf(path, 0, 0, "cannot read source file: %v", err)
		return nil
	}
	l.loading = append(l.loading, abs)
	defer func() { l.loading = l.loading[:len(l.loading)-1] }()

	ppRes := l.Proc.Process(preprocess.Input{Path: abs, Src: string(data)})
	m := &Module{Path: abs, Dir: filepath.Dir(abs), Src: ppRes.Src, Key: abs}
	m.Defs = l.Proc.Defs()
	m.Features = l.Proc.Features()
	f := parser.Parse(abs, ppRes.Src, l.Diag)
	m.File = f
	m.Name = f.Module
	if !isEntry {
		// Register by name for non-entry modules (first wins for duplicates).
		if _, exists := l.byName[m.Name]; !exists {
			l.byName[m.Name] = m
		}
	}
	l.byPath[abs] = m

	// Non-stdlib modules get the std.io prelude loaded (print/println/eprintln).
	if !l.isStdlibPath(abs) {
		if l.Prelude == nil && !l.preludeTried {
			l.preludeTried = true
			if p, _, _, err := l.resolveImport(nil, PreludeSpec); err == nil {
				l.Prelude = l.loadPath(p, false)
			}
		}
	}

	// Resolve imports.
	for _, imp := range f.Imports {
		targetPath, canonName, isStd, rerr := l.resolveImport(m, imp.Path)
		if rerr != nil {
			l.Diag.Errorf(abs, imp.Span().Start.Line, imp.Span().Start.Col, "%v", rerr)
			continue
		}
		// Detect direct self import.
		if absClean(targetPath) == abs {
			l.Diag.Errorf(abs, imp.Span().Start.Line, imp.Span().Start.Col, "module %q imports itself", m.Name)
			continue
		}
		dep := l.loadPath(targetPath, false)
		if dep == nil {
			continue
		}
		if isStd {
			dep.IsStdlib = true
		}
		m.Imports = append(m.Imports, dep)
		m.ImportMap = append(m.ImportMap, ImportBinding{Decl: imp, Target: dep})
		_ = canonName
	}
	l.Order = append(l.Order, m)
	return m
}

func shortPaths(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = filepath.Base(p)
	}
	return out
}

// AllModules returns modules in dependency order.
func (l *Loader) AllModules() []*Module {
	return l.Order
}

// Preprocessor exposes the shared preprocessor (for snapshots/features).
func (l *Loader) Preprocessor() *preprocess.Processor { return l.Proc }

func (l *Loader) isStdlibPath(abs string) bool {
	if l.Opts.StdlibRoot == "" {
		return false
	}
	root := absClean(l.Opts.StdlibRoot)
	a := absClean(abs)
	if a == root || strings.HasPrefix(a, root+string(filepath.Separator)) {
		return true
	}
	return false
}

// IsStdlib reports whether a module lives in the standard library tree.
func (l *Loader) IsStdlib(m *Module) bool {
	if m == nil {
		return false
	}
	return m.IsStdlib || l.isStdlibPath(m.Path)
}

// Prelude returns the loaded std.io module, if any.
func (l *Loader) PreludeModule() *Module { return l.Prelude }
