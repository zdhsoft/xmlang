// Package driver orchestrates the xmcpp compilation pipeline:
// loader -> desugar -> checker -> monomorph -> codegen -> clang.
package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/codegen"
	"github.com/xmcpp/xmcpp/compiler/desugar"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
	"github.com/xmcpp/xmcpp/compiler/monomorph"
	"github.com/xmcpp/xmcpp/compiler/preprocess"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Options controls a compile or run invocation.
type Options struct {
	Entry       string   // entry .xmcpp source file
	Output      string   // output binary path (build)
	StdlibRoot  string   // langlib root
	RuntimeDir  string   // compiler/runtime directory
	Clang       string   // clang binary
	EmitLLVM    bool     // print/emit LLVM IR instead of building
	LLVMOut     string   // path to write IR when EmitLLVM is set
	OptLevel    string   // clang optimization flag (-O0/-O2/...)
	KeepTemp    bool     // keep temporary files
	SearchPaths []string // extra module search paths
	Defines     []string // -D NAME[=value] preprocessor defines
	Features    []string // --feature=name
	Debug       bool     // debug build: injects __DEBUG__
	WarningsErr bool
}

func cliDefines(items []string) map[string]string {
	out := map[string]string{}
	for _, item := range items {
		name, val := preprocess.ParseDefineFlag(item)
		if name != "" {
			out[name] = val
		}
	}
	return out
}

func cliFeatures(items []string) map[string]bool {
	out := map[string]bool{}
	for _, f := range items {
		f = strings.TrimSpace(f)
		if f != "" {
			out[f] = true
		}
	}
	return out
}

func firstExisting(paths []string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func firstDir(paths []string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return ""
}

// findRepoRoot searches upward from the current dir and executable for a
// directory containing both langlib/ and compiler/runtime.
func findRepoRoot() string {
	dirs := []string{}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	for _, base := range dirs {
		d := base
		for i := 0; i < 8; i++ {
			cand := firstDir([]string{
				filepath.Join(d, "langlib"),
				filepath.Join(d, "..", "langlib"),
			})
			if cand != "" {
				root := filepath.Dir(cand)
				if st, err := os.Stat(filepath.Join(root, "compiler", "runtime", "runtime.c")); err == nil && !st.IsDir() {
					return root
				}
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return ""
}

// DefaultRuntimeDir resolves the runtime C source directory.
func (o *Options) DefaultRuntimeDir() string {
	if o.RuntimeDir != "" {
		return o.RuntimeDir
	}
	root := findRepoRoot()
	if root == "" {
		return "compiler/runtime"
	}
	return filepath.Join(root, "compiler", "runtime")
}

// DefaultStdlibRoot resolves langlib.
func (o *Options) DefaultStdlibRoot() string {
	if o.StdlibRoot != "" {
		return o.StdlibRoot
	}
	root := findRepoRoot()
	if root == "" {
		return "langlib"
	}
	return filepath.Join(root, "langlib")
}

// DefaultClang resolves the clang binary.
func (o *Options) DefaultClang() string {
	if o.Clang != "" {
		return o.Clang
	}
	cands := []string{
		"/opt/homebrew/opt/llvm/bin/clang",
		"/usr/local/opt/llvm/bin/clang",
		"/usr/bin/clang",
	}
	if p := firstExisting(cands); p != "" {
		return p
	}
	if p, err := exec.LookPath("clang"); err == nil {
		return p
	}
	return "clang"
}

// Result reports the outcome of a pipeline run.
type Result struct {
	IR      string // generated LLVM IR
	ExePath string // built executable path (if any)
	Diag    *diag.List
	Success bool
}

// Compile runs front-end phases and returns the textual LLVM IR.
func Compile(entry string, opts Options) *Result {
	list := &diag.List{WarningsAsErrors: opts.WarningsErr}
	res := &Result{Diag: list}

	l := loader.New(loader.Options{
		StdlibRoot:       opts.DefaultStdlibRoot(),
		SearchPaths:      opts.SearchPaths,
		IncludePaths:     opts.SearchPaths,
		WarningsAsErrors: opts.WarningsErr,
		PreprocessOpts: preprocess.Options{
			Defines:  cliDefines(opts.Defines),
			Features: cliFeatures(opts.Features),
			Debug:    opts.Debug,
		},
	}, list)
	entryMod := l.LoadEntry(entry)
	if entryMod == nil {
		return res
	}
	for _, m := range l.AllModules() {
		if m.File != nil {
			desugar.File(m.File)
		}
	}
	info := checker.Check(l, list)
	if info != nil {
		_ = monomorph.Run(info)
	}
	if list.HasErrors() {
		return res
	}
	ir := codegen.Emit(info, list)
	res.IR = ir
	res.Success = !list.HasErrors()
	return res
}

// Build compiles the entry to a standalone executable.
func Build(entry string, opts Options) *Result {
	res := Compile(entry, opts)
	if !res.Success {
		return res
	}
	if opts.LLVMOut != "" {
		_ = os.WriteFile(opts.LLVMOut, []byte(res.IR), 0o644)
	}
	if opts.EmitLLVM && opts.Output == "" {
		return res
	}

	tmpDir, err := os.MkdirTemp("", "xmcpp-*")
	if err != nil {
		res.Diag.Errorf("", 0, 0, "cannot create temp dir: %v", err)
		res.Success = false
		return res
	}
	if !opts.KeepTemp {
		defer os.RemoveAll(tmpDir)
	}
	llPath := filepath.Join(tmpDir, "prog.ll")
	if err := os.WriteFile(llPath, []byte(res.IR), 0o644); err != nil {
		res.Diag.Errorf("", 0, 0, "cannot write IR: %v", err)
		res.Success = false
		return res
	}

	out := opts.Output
	if out == "" {
		out = xm.StringCat("dist/", filepath.Base(entry))
		out = strings.TrimSuffix(out, filepath.Ext(entry))
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		res.Diag.Errorf("", 0, 0, "cannot create output dir: %v", err)
		res.Success = false
		return res
	}

	rtDir := opts.DefaultRuntimeDir()
	rtC := filepath.Join(rtDir, "runtime.c")
	sysC := filepath.Join(rtDir, "syscall_darwin.c")
	if p := firstExisting([]string{sysC}); p == "" {
		sysC = filepath.Join(rtDir, "syscall_darwin.c")
	}

	opt := opts.OptLevel
	if opt == "" {
		opt = "-O2"
	}
	args := []string{
		opt,
		"-Wno-override-module",
		"-Wno-deprecated-declarations",
		"-D_XOPEN_SOURCE=700",
		"-DXMCPP_RUNTIME_HAS_SYSCALL",
		llPath,
		rtC,
		sysC,
		"-lpthread",
		"-lm",
		"-o", out,
	}
	if runtime.GOOS == "darwin" {
		args = append(args, "-framework", "CoreFoundation")
	}
	cmd := exec.Command(opts.DefaultClang(), args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.Stdout = &stderr
	if err := cmd.Run(); err != nil {
		res.Diag.Errorf("", 0, 0, "clang failed: %v\n%s", err, stderr.String())
		res.Success = false
		return res
	}
	res.ExePath = out
	res.Success = true
	return res
}

// Run builds the entry and executes the resulting binary with args.
// It returns the process exit code.
func Run(entry string, args []string, opts Options) (int, *Result) {
	if opts.Output == "" {
		opts.Output = filepath.Join(os.TempDir(), "xmcpp-run-"+filepath.Base(strings.TrimSuffix(entry, filepath.Ext(entry))))
	}
	res := Build(entry, opts)
	if !res.Success {
		return 1, res
	}
	cmd := exec.Command(res.ExePath, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), res
		}
		res.Diag.Errorf("", 0, 0, "run failed: %v", err)
		return 1, res
	}
	return 0, res
}
