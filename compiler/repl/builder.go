package repl

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/xmcpp/xmcpp/compiler/driver"
)

// toolchain builds REPL turn executables using precompiled runtime objects so
// that each turn only pays for compiling/linking the generated module.
type toolchain struct {
	clang      string
	optLevel   string
	runtimeDir string

	once       sync.Once
	initErr    error
	runtimeObj string
	sysObj     string
	progLL     string
	progExe    string
}

func newToolchain(opts *driver.Options, workDir string) *toolchain {
	clang := opts.DefaultClang()
	opt := opts.OptLevel
	if opt == "" {
		opt = "-O2"
	}
	return &toolchain{
		clang:      clang,
		optLevel:   opt,
		runtimeDir: opts.DefaultRuntimeDir(),
		runtimeObj: filepath.Join(workDir, "runtime.o"),
		sysObj:     filepath.Join(workDir, "syscall.o"),
		progLL:     filepath.Join(workDir, "prog.ll"),
		progExe:    filepath.Join(workDir, "prog"),
	}
}

func (t *toolchain) prepare() error {
	t.once.Do(func() {
		t.initErr = t.compileObjects()
	})
	return t.initErr
}

func (t *toolchain) compileObjects() error {
	rtC := filepath.Join(t.runtimeDir, "runtime.c")
	if _, err := os.Stat(rtC); err != nil {
		return fmt.Errorf("runtime source not found: %s", rtC)
	}
	sysC := filepath.Join(t.runtimeDir, "syscall_"+runtime.GOOS+".c")
	if _, err := os.Stat(sysC); err != nil {
		for _, cand := range []string{"syscall_darwin.c", "syscall_linux.c", "syscall_windows.c"} {
			p := filepath.Join(t.runtimeDir, cand)
			if _, err := os.Stat(p); err == nil {
				sysC = p
				break
			}
		}
	}
	if _, err := os.Stat(sysC); err != nil {
		return fmt.Errorf("platform syscall source not found in %s", t.runtimeDir)
	}
	if out, err := t.runClang("-c", t.optLevel, "-Wno-override-module", "-Wno-deprecated-declarations", "-D_XOPEN_SOURCE=700", "-DXMCPP_RUNTIME_HAS_SYSCALL", rtC, "-o", t.runtimeObj); err != nil {
		return fmt.Errorf("failed to compile runtime: %v\n%s", err, out)
	}
	if out, err := t.runClang("-c", t.optLevel, "-Wno-override-module", "-DXMCPP_RUNTIME_HAS_SYSCALL", sysC, "-o", t.sysObj); err != nil {
		return fmt.Errorf("failed to compile syscall layer: %v\n%s", err, out)
	}
	return nil
}

func (t *toolchain) runClang(args ...string) (string, error) {
	cmd := exec.Command(t.clang, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

type buildError struct {
	Output string
}

func (e *buildError) Error() string { return "clang failed" }

// link compiles IR into an executable and returns its path.
func (t *toolchain) link(ir string) (string, error) {
	if err := t.prepare(); err != nil {
		return "", err
	}
	if err := os.WriteFile(t.progLL, []byte(ir), 0o644); err != nil {
		return "", err
	}
	linkArgs := []string{
		t.optLevel,
		"-Wno-override-module",
		"-Wno-deprecated-declarations",
		"-D_XOPEN_SOURCE=700",
		"-DXMCPP_RUNTIME_HAS_SYSCALL",
		t.progLL, t.runtimeObj, t.sysObj,
		"-lpthread", "-lm",
		"-o", t.progExe,
	}
	if runtime.GOOS == "darwin" {
		linkArgs = append(linkArgs, "-framework", "CoreFoundation")
	}
	out, err := t.runClang(linkArgs...)
	if err != nil {
		return "", &buildError{Output: out}
	}
	return t.progExe, nil
}

type runResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
	Err      error
}

func runExecutable(ctx context.Context, exe string) runResult {
	cmd := exec.CommandContext(ctx, exe)
	// REPL input is owned by the host process; user programs should not
	// accidentally consume scripted/stdin bytes from the REPL session.
	cmd.Stdin = nil
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := runResult{Stdout: outBuf.String(), Stderr: errBuf.String()}
	if ctx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
		return res
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.Err = err
			res.ExitCode = -1
		}
	}
	return res
}

// sanitizeClangOutput extracts concise compiler error messages from clang's
// stderr so the REPL doesn't expose temporary IR file paths.
func sanitizeClangOutput(out string) string {
	var msgs []string
	seen := map[string]bool{}
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m == "" || strings.HasPrefix(m, "clang failed") {
			return
		}
		if !seen[m] {
			seen[m] = true
			msgs = append(msgs, m)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, marker := range []string{": fatal error: ", ": error: "} {
			if idx := strings.Index(line, marker); idx >= 0 {
				add(line[idx+len(marker):])
				line = ""
				break
			}
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "error: ") {
			add(strings.TrimPrefix(line, "error: "))
		}
	}
	if len(msgs) == 0 {
		for _, line := range strings.Split(out, "\n") {
			if t := strings.TrimSpace(line); t != "" {
				return t
			}
		}
		return "compilation failed"
	}
	return strings.Join(msgs, "\n")
}
