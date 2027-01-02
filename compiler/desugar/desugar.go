// Package desugar lowers xmcpp syntactic sugar into core AST forms.
//
// The transformations here are deliberately small and mechanical:
//   - template strings  `a${x}b`  ->  "a" + string(x) + "b"
//   - short declarations `x := e` -> auto x = e (the Short flag is kept for diagnostics)
//
// Control-flow sugar that needs type information (optional chaining, null
// coalescing, range loops, destructuring, block break/out, defer) is lowered
// by the code generator, which shares the checker's type annotations.
package desugar

import (
	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// File lowers a single parsed file in place.
func File(f *ast.File) {
	if f == nil {
		return
	}
	for _, d := range f.Decls {
		lowerDecl(d)
	}
}

func lowerDecl(d ast.Decl) {
	switch x := d.(type) {
	case *ast.FuncDecl:
		lowerBlock(x.Body)
	case *ast.ClassDecl:
		for _, fld := range x.Fields {
			fld.Init = lowerExpr(fld.Init)
		}
		for _, sf := range x.StaticFields {
			sf.Init = lowerExpr(sf.Init)
		}
		for _, m := range x.Methods {
			lowerFunc(m)
		}
		for _, c := range x.Constructors {
			lowerFunc(c)
		}
		if x.Destructor != nil {
			lowerFunc(x.Destructor)
		}
		for _, ib := range x.Inits {
			if ib != nil {
				lowerBlock(ib.Body)
			}
		}
	case *ast.VarDecl:
		x.Init = lowerExpr(x.Init)
		if x.Short {
			// `name := expr` is exactly `auto name = expr`; normalize the node.
			x.Auto = true
			x.Short = false
		}
	}
}

func lowerFunc(f *ast.FuncDecl) {
	if f == nil {
		return
	}
	lowerBlock(f.Body)
}

func lowerBlock(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	for i, s := range b.Stmts {
		b.Stmts[i] = lowerStmt(s)
	}
}

func lowerStmt(s ast.Stmt) ast.Stmt {
	switch x := s.(type) {
	case *ast.BlockStmt:
		lowerBlock(x)
	case *ast.ExprStmt:
		x.X = lowerExpr(x.X)
	case *ast.DeclStmt:
		switch d := x.Decl.(type) {
		case *ast.VarDecl:
			d.Init = lowerExpr(d.Init)
			if d.Short {
				d.Auto = true
				d.Short = false
			}
		case *ast.FuncDecl:
			lowerFunc(d)
		case *ast.ClassDecl:
			lowerDecl(d)
		}
	case *ast.IfStmt:
		if x.Init != nil {
			x.Init.Init = lowerExpr(x.Init.Init)
		}
		x.Cond = lowerExpr(x.Cond)
		x.Then = lowerStmt(x.Then)
		if x.Else != nil {
			x.Else = lowerStmt(x.Else)
		}
	case *ast.WhileStmt:
		x.Cond = lowerExpr(x.Cond)
		x.Body = lowerStmt(x.Body)
	case *ast.DoWhileStmt:
		x.Body = lowerStmt(x.Body)
		x.Cond = lowerExpr(x.Cond)
	case *ast.ForStmt:
		if x.Init != nil {
			x.Init = lowerStmt(x.Init)
		}
		x.Cond = lowerExpr(x.Cond)
		x.Step = lowerExpr(x.Step)
		x.Body = lowerStmt(x.Body)
	case *ast.RangeForStmt:
		x.Iterable = lowerExpr(x.Iterable)
		x.Body = lowerStmt(x.Body)
	case *ast.SwitchStmt:
		if x.Init != nil {
			x.Init.Init = lowerExpr(x.Init.Init)
		}
		x.Expr = lowerExpr(x.Expr)
		for i := range x.Cases {
			for j, e := range x.Cases[i].Exprs {
				x.Cases[i].Exprs[j] = lowerExpr(e)
			}
			for j, st := range x.Cases[i].Body {
				x.Cases[i].Body[j] = lowerStmt(st)
			}
		}
	case *ast.LabeledStmt:
		x.Stmt = lowerStmt(x.Stmt)
	case *ast.ReturnStmt:
		x.Value = lowerExpr(x.Value)
		for i, e := range x.Multi {
			x.Multi[i] = lowerExpr(e)
		}
	case *ast.DeferStmt:
		x.X = lowerExpr(x.X)
	case *ast.ThrowStmt:
		x.X = lowerExpr(x.X)
	case *ast.TryStmt:
		lowerBlock(x.Body)
		for i := range x.Catches {
			lowerBlock(x.Catches[i].Body)
		}
		lowerBlock(x.Finally)
	case *ast.DestructureStmt:
		x.Value = lowerExpr(x.Value)
	case *ast.SendStmt:
		x.Chan = lowerExpr(x.Chan)
		x.Value = lowerExpr(x.Value)
	case *ast.GoStmt:
		x.Call = lowerExpr(x.Call)
	case *ast.SelectStmt:
		for i := range x.Cases {
			x.Cases[i].Chan = lowerExpr(x.Cases[i].Chan)
			x.Cases[i].Value = lowerExpr(x.Cases[i].Value)
			for j, st := range x.Cases[i].Body {
				x.Cases[i].Body[j] = lowerStmt(st)
			}
		}
	case *ast.YieldStmt:
	}
	return s
}

func lowerExpr(e ast.Expr) ast.Expr {
	if e == nil {
		return nil
	}
	switch x := e.(type) {
	case *ast.TemplateExpr:
		return lowerTemplate(x)
	case *ast.UnaryExpr:
		x.X = lowerExpr(x.X)
	case *ast.UpdateExpr:
		x.X = lowerExpr(x.X)
	case *ast.BinaryExpr:
		x.L = lowerExpr(x.L)
		x.R = lowerExpr(x.R)
	case *ast.AssignExpr:
		x.L = lowerExpr(x.L)
		x.R = lowerExpr(x.R)
	case *ast.TernaryExpr:
		x.Cond = lowerExpr(x.Cond)
		x.Then = lowerExpr(x.Then)
		x.Else = lowerExpr(x.Else)
	case *ast.GroupExpr:
		x.X = lowerExpr(x.X)
	case *ast.CallExpr:
		x.Fun = lowerExpr(x.Fun)
		for i := range x.Args {
			x.Args[i].Value = lowerExpr(x.Args[i].Value)
		}
		if x.Init != nil {
			lowerExpr(x.Init)
		}
	case *ast.InitListExpr:
		for i := range x.Elems {
			x.Elems[i].Value = lowerExpr(x.Elems[i].Value)
		}
	case *ast.IndexExpr:
		x.X = lowerExpr(x.X)
		x.Index = lowerExpr(x.Index)
	case *ast.MemberExpr:
		x.X = lowerExpr(x.X)
	case *ast.MemberRefExpr:
		x.X = lowerExpr(x.X)
		x.Ref = lowerExpr(x.Ref)
	case *ast.RangeExpr:
		x.Start = lowerExpr(x.Start)
		x.End = lowerExpr(x.End)
	case *ast.SpreadExpr:
		x.X = lowerExpr(x.X)
	case *ast.AwaitExpr:
		x.X = lowerExpr(x.X)
	case *ast.RecvExpr:
		x.X = lowerExpr(x.X)
	case *ast.NameOfExpr:
		// Argument is not evaluated; leave as syntax for name extraction.
	case *ast.ReflectExpr:
		x.X = lowerExpr(x.X)
	case *ast.LambdaExpr:
		lowerBlock(x.Body)
	case *ast.BadExpr:
	}
	return e
}

// lowerTemplate rewrites `a${x}b` into `"a" + string(x) + "b"`.
func lowerTemplate(t *ast.TemplateExpr) ast.Expr {
	if len(t.Parts) == 0 {
		return &ast.StringLit{Value: "", Raw: "", Base: t.Base}
	}
	asString := func(p ast.Expr) ast.Expr {
		if sl, ok := p.(*ast.StringLit); ok {
			return sl
		}
		fun := &ast.Ident{Name: "string", Base: ast.Base{Range: t.Range}}
		call := &ast.CallExpr{Fun: fun, Args: []ast.CallArg{{Value: p}}, Base: t.Base}
		return call
	}
	cur := asString(t.Parts[0])
	for _, p := range t.Parts[1:] {
		cur = &ast.BinaryExpr{Op: "+", L: cur, R: asString(p), Base: t.Base}
	}
	return cur
}

// lowerSlice lowers all files in a slice.
func Files(files []*ast.File) {
	for _, f := range files {
		File(f)
	}
}

var _ = xm.Trim
