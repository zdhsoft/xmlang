// Command xmcpp is the xmcpp language compiler driver.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/driver"
	"github.com/xmcpp/xmcpp/compiler/repl"
	"github.com/zdhsoft/xmutilsgo/xm"
)

const usageText = `xmcpp - xmcpp language compiler

Usage:
  xmcpp <file.xmcpp>              compile and run
  xmcpp run <file.xmcpp> [args]   compile and run
  xmcpp build <file.xmcpp> ...    compile to standalone executable
  xmcpp check <file.xmcpp>        type-check only
  xmcpp repl                      start interactive REPL (also xmcpp on a TTY)
  xmcpp --emit-llvm <file>        print LLVM IR
  xmcpp                           load xmcpp.toml when present, otherwise REPL on a TTY
  xmcpp --help                    show this help

Compile switches:
  -D NAME[=value]                 command-line compile switch
  --feature=name                  enable a feature flag (also --feature name)
  --debug, -g                     debug build (__DEBUG__ is defined)
`

func main() {
	cmd := ""
	opts := driver.Options{}
	var files []string
	var runArgs []string
	emitOnly := false
	checkOnly := false

	args := os.Args[1:]
	i := 0
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "run", "build", "check", "repl":
			cmd = args[0]
			i = 1
		}
	}
	for ; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--help" || a == "-h":
			fmt.Print(usageText)
			os.Exit(0)
		case a == "--version" || a == "-v":
			fmt.Println("xmcpp 0.1.0")
			os.Exit(0)
		case a == "--emit-llvm":
			emitOnly = true
		case a == "--debug" || a == "-g":
			opts.Debug = true
		case strings.HasPrefix(a, "--feature="):
			opts.Features = append(opts.Features, strings.TrimPrefix(a, "--feature="))
		case a == "--feature" && i+1 < len(args):
			i++
			opts.Features = append(opts.Features, args[i])
		case a == "-D" && i+1 < len(args):
			i++
			opts.Defines = append(opts.Defines, args[i])
		case strings.HasPrefix(a, "-D"):
			opts.Defines = append(opts.Defines, strings.TrimPrefix(a, "-D"))
		case a == "-o" && i+1 < len(args):
			i++
			opts.Output = args[i]
		case strings.HasPrefix(a, "-O"):
			opts.OptLevel = a
		case a == "--keep-temp":
			opts.KeepTemp = true
		case a == "--warnings-as-errors":
			opts.WarningsErr = true
		case strings.HasPrefix(a, "-"):
			// ignore unknown flags for forward compatibility
		default:
			if strings.HasSuffix(a, ".xmcpp") {
				files = append(files, a)
			} else if cmd == "run" && len(files) > 0 {
				runArgs = append(runArgs, a)
			}
		}
	}

	if cmd == "repl" {
		os.Exit(repl.Run(opts))
	}

	tomlOutputs := map[string]string{}
	if len(files) == 0 && cmd != "repl" {
		if cfgPath := driver.FindProjectConfig("."); cfgPath != "" {
			cfg, err := driver.LoadProjectConfig(cfgPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "cannot load %s: %v\n", cfgPath, err)
				os.Exit(1)
			}
			files, tomlOutputs = driver.ResolveEntries(nil, cfg)
		}
	}
	if len(files) == 0 && cmd == "" && repl.IsTerminal(os.Stdin) {
		os.Exit(repl.Run(opts))
	}
	if len(files) == 0 {
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}

	if checkOnly {
		cmd = "check"
	}
	if emitOnly {
		opts.EmitLLVM = true
	}

	exitCode := 0
	cliOutput := opts.Output
	for _, f := range files {
		opts.Output = cliOutput
		if opts.Output == "" {
			if out, ok := tomlOutputs[f]; ok {
				opts.Output = out
			}
		} else if len(files) > 1 && (strings.HasSuffix(opts.Output, "/") || isDir(opts.Output)) {
			base := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
			opts.Output = filepath.Join(opts.Output, base)
		}
		switch cmd {
		case "build":
			res := driver.Build(f, opts)
			if res.Diag.Len() > 0 {
				fmt.Fprint(os.Stderr, res.Diag.String())
			}
			if !res.Success {
				exitCode = 1
				continue
			}
			if res.ExePath != "" {
				fmt.Println(xm.StringCat("built ", res.ExePath))
			}
		case "check":
			res := driver.Compile(f, opts)
			if res.Diag.Len() > 0 {
				fmt.Fprint(os.Stderr, res.Diag.String())
			}
			if !res.Success {
				exitCode = 1
				continue
			}
			fmt.Println("OK")
		default:
			// direct run / run
			if opts.EmitLLVM {
				res := driver.Compile(f, opts)
				if res.Diag.Len() > 0 {
					fmt.Fprint(os.Stderr, res.Diag.String())
				}
				if !res.Success {
					exitCode = 1
					continue
				}
				fmt.Print(res.IR)
				continue
			}
			runOpts := opts
			if runOpts.Output == "" {
				runOpts.Output = filepath.Join(os.TempDir(), xm.StringCat("xmcpp-run-", filepath.Base(strings.TrimSuffix(f, filepath.Ext(f)))))
			}
			code, res := driver.Run(f, runArgs, runOpts)
			if res.Diag.Len() > 0 {
				fmt.Fprint(os.Stderr, res.Diag.String())
			}
			if !res.Success || code != 0 {
				exitCode = 1
			}
			if !res.Success {
				continue
			}
			if code != 0 {
				os.Exit(code)
			}
		}
	}
	os.Exit(exitCode)
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
