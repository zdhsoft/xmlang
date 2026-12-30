// Command xmcpp is the xmcpp language compiler driver.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/desugar"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: xmcpp <file>")
		os.Exit(2)
	}
	path := os.Args[len(os.Args)-1]
	list := &diag.List{}
	l := loader.New(loader.Options{StdlibRoot: findLanglib()}, list)
	entry := l.LoadEntry(path)
	if entry == nil {
		fmt.Print(list.String())
		os.Exit(1)
	}
	for _, m := range l.AllModules() {
		desugar.File(m.File)
	}
	info := checker.Check(l, list)
	_ = info
	if list.Len() > 0 {
		fmt.Print(list.String())
	}
	if list.HasErrors() {
		os.Exit(1)
	}
	fmt.Println("OK")
}

func findLanglib() string {
	dirs := []string{"langlib", "../langlib", "../../langlib"}
	for _, d := range dirs {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			if abs, err := filepath.Abs(d); err == nil {
				return abs
			}
			return d
		}
	}
	return "langlib"
}
