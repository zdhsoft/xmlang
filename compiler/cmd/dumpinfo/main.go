package main

import (
	"fmt"
	"os"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/desugar"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
)

func main() {
	path := os.Args[len(os.Args)-1]
	list := &diag.List{}
	l := loader.New(loader.Options{StdlibRoot: "langlib"}, list)
	_ = l.LoadEntry(path)
	for _, m := range l.AllModules() {
		desugar.File(m.File)
	}
	info := checker.Check(l, list)
	fmt.Println("diags:", list.Len())
	if list.Len() > 0 {
		fmt.Print(list.String())
	}
	fmt.Println("modules:", len(info.Modules), "classes:", len(info.Classes), "funcs:", len(info.AllFuncs))
	for _, m := range info.Modules {
		fmt.Printf("MOD %s entry=%v std=%v globals=%d funcs=%d\n", m.Name, m.IsEntry, m.IsStdlib, len(m.GlobalOrd), len(m.Funcs))
	}
	for _, fn := range info.AllFuncs {
		if fn.Mod != nil && !fn.Mod.IsStdlib {
			fmt.Printf("FN %s.%s recv=%v ctor=%v static=%v result=%v\n", fn.Mod.Name, fn.Name, fn.Receiver != nil, fn.IsCtor, fn.IsStatic, fn.Result)
		}
	}
	// Dump calls in entry + std modules
	for _, m := range l.AllModules() {
		if m.IsEntry {
			ast.Walk(m.File, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					fmt.Printf("CALL line %d: fun=%T %#v -> info=%+v\n", c.Span().Start.Line, c.Fun, c.Fun, info.Calls[c])
					if ci := info.Calls[c]; ci != nil {
						fmt.Printf("   args=%v type=%v\n", ci.Args, info.Types[c])
					}
				}
				return true
			})
		}
	}
}
