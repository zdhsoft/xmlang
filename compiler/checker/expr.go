package checker

import (
	"strconv"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// ---------------------------------------------------------------------------
// Constant evaluation
// ---------------------------------------------------------------------------

// constInt evaluates an integer constant expression at compile time.
func (c *Checker) constInt(e ast.Expr) (int64, bool) {
	switch x := e.(type) {
	case *ast.IntLit:
		return parseIntLitValue(x)
	case *ast.UnaryExpr:
		if x.Op == "-" || x.Op == "+" || x.Op == "~" || x.Op == "!" {
			v, ok := c.constInt(x.X)
			if !ok {
				return 0, false
			}
			return applyUnaryConst(x.Op, v), true
		}
	case *ast.BinaryExpr:
		a, aok := c.constInt(x.L)
		b, bok := c.constInt(x.R)
		if !aok || !bok {
			return 0, false
		}
		if v, ok := applyBinaryConst(x.Op, a, b); ok {
			return v, true
		}
	case *ast.GroupExpr:
		return c.constInt(x.X)
	case *ast.Ident:
		if sym, ok := c.resolveConstIdent(x.Name); ok && sym.Kind == SymEnumMember && sym.EnumMem != nil {
			return sym.EnumMem.Value, true
		}
	case *ast.MemberExpr:
		if sym, ok := c.resolveConstMember(x); ok && sym.Kind == SymEnumMember && sym.EnumMem != nil {
			return sym.EnumMem.Value, true
		}
	}
	return 0, false
}

func (c *Checker) constString(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.StringLit:
		return x.Value, true
	case *ast.TemplateExpr:
		out := ""
		for _, p := range x.Parts {
			if sl, ok := p.(*ast.StringLit); ok {
				out += sl.Value
			} else if s, ok := c.constString(p); ok {
				out += s
			} else {
				return "", false
			}
		}
		return out, true
	case *ast.GroupExpr:
		return c.constString(x.X)
	}
	return "", false
}

func parseIntLitValue(x *ast.IntLit) (int64, bool) {
	s := strings.ReplaceAll(x.Value, "_", "")
	if s == "" {
		return 0, false
	}
	u, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return int64(u), true
}

func parseFloatLitValue(x *ast.FloatLit) (float64, bool) {
	v, err := strconv.ParseFloat(strings.ReplaceAll(x.Value, "_", ""), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func applyUnaryConst(op string, v int64) int64 {
	switch op {
	case "-":
		return -v
	case "+":
		return v
	case "~":
		return ^v
	case "!":
		if v == 0 {
			return 1
		}
		return 0
	}
	return v
}

func applyBinaryConst(op string, a, b int64) (int64, bool) {
	switch op {
	case "+":
		return a + b, true
	case "-":
		return a - b, true
	case "*":
		return a * b, true
	case "/":
		if b == 0 {
			return 0, false
		}
		return a / b, true
	case "%":
		if b == 0 {
			return 0, false
		}
		return a % b, true
	case "<<":
		return a << uint(b), true
	case ">>":
		return a >> uint(b), true
	case "&":
		return a & b, true
	case "|":
		return a | b, true
	case "^":
		return a ^ b, true
	case "==":
		if a == b {
			return 1, true
		}
		return 0, true
	case "!=":
		if a != b {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func (c *Checker) resolveConstIdent(name string) (*Sym, bool) {
	if c.mod == nil {
		return nil, false
	}
	sym := c.lookupTopLevel(c.mod, name)
	if sym == nil {
		return nil, false
	}
	return sym, true
}

func (c *Checker) resolveConstMember(m *ast.MemberExpr) (*Sym, bool) {
	if m == nil {
		return nil, false
	}
	id, ok := m.X.(*ast.Ident)
	if !ok {
		return nil, false
	}
	// Module alias?
	if c.mod != nil {
		if md, ok := c.mod.Aliases[id.Name]; ok {
			if sym, ok := md.Exports[m.Name]; ok {
				return sym, true
			}
		}
	}
	td := c.resolveTypeByName(id.Name)
	if td == nil {
		return nil, false
	}
	if td.Kind == "enum" {
		if em := findEnumMember(td, m.Name); em != nil {
			return &Sym{Kind: SymEnumMember, Name: em.Name, EnumMem: em, TypeDef: td, Type: td.Sem}, true
		}
	}
	return nil, false
}

func (c *Checker) resolveTypeByName(name string) *TypeDef {
	if c.mod == nil {
		return nil
	}
	return c.lookupTypeDef(c.mod, name)
}

// ---------------------------------------------------------------------------
// Expression checker entry
// ---------------------------------------------------------------------------

// checkExpr resolves and validates an expression, memoizing its type.
func (c *Checker) checkExpr(node ast.Expr, expected bool) *types.Type {
	if node == nil {
		return types.Unknown
	}
	if t, ok := c.Info.Types[node]; ok && t != nil {
		return t
	}
	var t *types.Type
	switch e := node.(type) {
	case *ast.IntLit:
		t = intLitType(e)
	case *ast.FloatLit:
		t = types.F64
	case *ast.BoolLit:
		t = types.Bool
	case *ast.CharLit:
		t = types.Char
	case *ast.StringLit:
		t = types.String
	case *ast.NilLit:
		t = types.Nil
	case *ast.Ident:
		t = c.checkIdent(e)
	case *ast.GroupExpr:
		t = c.checkExpr(e.X, expected)
	case *ast.TypeExprNode:
		t = c.checkTypeExpr(e)
	case *ast.UnaryExpr:
		t = c.checkUnary(e)
	case *ast.UpdateExpr:
		t = c.checkUpdate(e)
	case *ast.BinaryExpr:
		t = c.checkBinary(e)
	case *ast.AssignExpr:
		t = c.checkAssign(e)
	case *ast.TernaryExpr:
		t = c.checkTernary(e, expected)
	case *ast.CallExpr:
		t = c.checkCall(e)
	case *ast.MemberExpr:
		t = c.checkMember(e)
	case *ast.MemberRefExpr:
		t = c.checkMemberRef(e)
	case *ast.IndexExpr:
		t = c.checkIndex(e)
	case *ast.RangeExpr:
		lt := c.checkExpr(e.Start, false)
		rt := c.checkExpr(e.End, false)
		if lt != nil && !lt.IsInteger() && lt.Kind != types.KindUnknown {
			c.diagAt(e.Start, "range start must be an integer, got %s", lt.String())
		}
		if rt != nil && !rt.IsInteger() && rt.Kind != types.KindUnknown {
			c.diagAt(e.End, "range end must be an integer, got %s", rt.String())
		}
		if lt == nil || lt.Kind == types.KindUnknown {
			lt = types.I32
		}
		t = &types.Type{Kind: types.KindRange, Name: "range", Elem: lt, Args: []*types.Type{lt}}
	case *ast.SpreadExpr:
		t = c.checkExpr(e.X, false)
	case *ast.AwaitExpr:
		xt := c.checkExpr(e.X, false)
		if !c.asyncOK {
			c.diagAt(e, "await is only allowed inside an async function, async lambda or main")
		}
		if xt != nil && xt.Kind == types.KindPromise {
			t = xt.Elem
		} else if xt != nil && xt.Kind != types.KindUnknown {
			c.diagAt(e, "await requires a Promise<T>, got %s", xt.String())
			t = types.Unknown
		} else {
			t = types.Unknown
		}
	case *ast.LambdaExpr:
		t = c.checkLambda(e)
	case *ast.InitListExpr:
		t = c.checkInitList(e, nil)
	case *ast.NameOfExpr:
		t = c.checkNameOf(e)
	case *ast.ReflectExpr:
		t = c.checkReflect(e)
	case *ast.TemplateExpr:
		for _, p := range e.Parts {
			if _, ok := p.(*ast.StringLit); ok {
				continue
			}
			c.checkExpr(p, false)
		}
		t = types.String
	case *ast.BadExpr:
		t = types.Unknown
	default:
		t = types.Unknown
	}
	if t == nil {
		t = types.Unknown
	}
	c.Info.Types[node] = t
	return t
}

func intLitType(e *ast.IntLit) *types.Type {
	switch e.Suffix {
	case "i8":
		return types.I8
	case "i16":
		return types.I16
	case "i32", "i":
		return types.I32
	case "i64":
		return types.I64
	case "i128":
		return types.I128
	case "u":
		return types.U32
	case "u8":
		return types.U8
	case "u16":
		return types.U16
	case "u32":
		return types.U32
	case "u64":
		return types.U64
	case "u128":
		return types.U128
	}
	// Unsuffixed literal defaults to i32 unless it does not fit.
	if v, ok := parseIntLitValue(e); ok {
		if v >= -2147483648 && v <= 2147483647 {
			return types.I32
		}
		if v >= -9223372036854775808 && v <= 9223372036854775807 {
			return types.I64
		}
	}
	return types.I64
}

func (c *Checker) checkTypeExpr(e *ast.TypeExprNode) *types.Type {
	var t *types.Type
	if e.Type != nil {
		t = c.resolveTypeRefIn(c.mod, e.Type)
	} else {
		t = types.Unknown
	}
	return types.TypeValue(t)
}

// ---------------------------------------------------------------------------
// Identifiers
// ---------------------------------------------------------------------------

// specialIdent resolves the compile-time special identifiers defined in
// §12.6 of the language specification. Returns (nil, nil) for ordinary names.
func (c *Checker) specialIdent(e *ast.Ident) (*Sym, *types.Type) {
	switch e.Name {
	case "__LINE__":
		line := int64(e.Span().Start.Line)
		return &Sym{Kind: SymSpecial, Name: "__LINE__", SpecialKind: "__LINE__", SpecialInt: line, Type: types.I32}, types.I32
	case "__FILE__":
		file := e.Span().Start.File
		if file == "" {
			file = c.filePath()
		}
		return &Sym{Kind: SymSpecial, Name: "__FILE__", SpecialKind: "__FILE__", SpecialText: file, Type: types.String}, types.String
	case "__FUNC__":
		name := c.currentFuncDisplayName()
		return &Sym{Kind: SymSpecial, Name: "__FUNC__", SpecialKind: "__FUNC__", SpecialText: name, Type: types.String}, types.String
	case "__CLASS__":
		name := c.currentClassDisplayName()
		return &Sym{Kind: SymSpecial, Name: "__CLASS__", SpecialKind: "__CLASS__", SpecialText: name, Type: types.String}, types.String
	}
	return nil, nil
}

// currentFuncDisplayName implements the __FUNC__ value: the current function
// name, including concrete type arguments for generic instantiations.
func (c *Checker) currentFuncDisplayName() string {
	if c.curFunc == nil {
		return ""
	}
	name := c.curFunc.Name
	if name == "" && c.curFunc.Decl != nil {
		name = c.curFunc.Decl.Name
	}
	if c.curFunc.Receiver != nil && c.curFunc.IsCtor {
		name = c.curFunc.Receiver.Name
	}
	if c.curFunc.IsDtor {
		if c.curFunc.Receiver != nil {
			name = "~" + c.curFunc.Receiver.Name
		}
	}
	if len(c.curFunc.TypeParams) > 0 {
		// Generic function: append concrete type arguments when bound via the
		// active type parameter environment.
		var args []string
		if c.curTypeArgs != nil {
			for _, tp := range c.curFunc.TypeParams {
				if at, ok := c.curTypeArgs[tp.Name]; ok && at != nil {
					args = append(args, at.String())
				}
			}
		}
		if len(args) == len(c.curFunc.TypeParams) && len(args) > 0 {
			name += "<" + strings.Join(args, ", ") + ">"
		}
	}
	return name
}

// currentClassDisplayName implements the __CLASS__ value.
func (c *Checker) currentClassDisplayName() string {
	if c.curType == nil {
		return ""
	}
	if c.curType.Kind != "class" && c.curType.Kind != "struct" {
		return ""
	}
	name := c.curType.Name
	if len(c.curType.TypeParams) > 0 && c.curTypeArgs != nil {
		var args []string
		for _, tp := range c.curType.TypeParams {
			if at, ok := c.curTypeArgs[tp.Name]; ok && at != nil {
				args = append(args, at.String())
			}
		}
		if len(args) == len(c.curType.TypeParams) && len(args) > 0 {
			name += "<" + strings.Join(args, ", ") + ">"
		}
	}
	return name
}

func (c *Checker) checkIdent(e *ast.Ident) *types.Type {
	// 0. Compile-time special identifiers (__LINE__, __FUNC__, __CLASS__, __FILE__).
	if sym, t := c.specialIdent(e); sym != nil {
		c.Info.Idents[e] = sym
		c.Info.Syms[e] = sym
		c.Info.Types[e] = t
		return t
	}
	// 1. Locals / parameters (including implicit `this`).
	if v := c.lookupLocal(e.Name); v != nil {
		c.Info.Idents[e] = &Sym{Kind: SymVar, Name: e.Name, Var: v, Type: v.Type}
		c.Info.Syms[e] = c.Info.Idents[e]
		return v.Type
	}
	// 2. `this` / `super`.
	if e.Name == "this" && c.curType != nil {
		t := c.curType.Sem
		sym := &Sym{Kind: SymVar, Name: "this", Type: t}
		c.Info.Idents[e] = sym
		c.Info.Syms[e] = sym
		return t
	}
	if e.Name == "super" && c.curType != nil && c.curType.Base != nil {
		t := c.curType.Base.Sem
		sym := &Sym{Kind: SymSuper, Name: "super", Type: t}
		c.Info.Idents[e] = sym
		c.Info.Syms[e] = sym
		return t
	}
	// 3. Implicit member of the enclosing class/struct.
	if c.curType != nil {
		if fi := findField(c.curType, e.Name); fi != nil && !fi.Static {
			c.checkMemberAccess(e, fi.Owner, fi.Access, e.Name, "field")
			sym := &Sym{Kind: SymField, Name: e.Name, Field: fi, Type: fi.Type, ImplicitThis: true}
			c.Info.Idents[e] = sym
			c.Info.Syms[e] = sym
			return fi.Type
		}
		if sf := findStaticField(c.curType, e.Name); sf != nil {
			c.checkMemberAccess(e, sf.Owner, sf.Access, e.Name, "static field")
			sym := &Sym{Kind: SymVar, Name: e.Name, Var: sf, Type: sf.Type, Static: true}
			c.Info.Idents[e] = sym
			c.Info.Syms[e] = sym
			return sf.Type
		}
		if ms := c.findMethodInHierarchy(c.curType, e.Name, c.resolveTypeArgs(e.TypeArgs)); len(ms) > 0 {
			fi, _ := c.pickOverload(ms, nil, nil)
			if fi != nil {
				c.checkMemberAccess(e, fi.Receiver, fi.Access, e.Name, "method")
				return types.FuncType(methodTypes(fi), fi.Result)
			}
		}
	}
	// 4. Module-level / imported symbols.
	if c.mod != nil {
		if sym := c.lookupTopLevel(c.mod, e.Name); sym != nil {
			c.Info.Idents[e] = sym
			c.Info.Syms[e] = sym
			return c.symType(sym)
		}
	}
	// 5. Builtin type in expression position.
	if bt := types.Builtin(e.Name); bt != nil {
		sym := &Sym{Kind: SymType, Name: e.Name, Type: types.TypeValue(bt)}
		c.Info.Idents[e] = sym
		c.Info.Syms[e] = sym
		return types.TypeValue(bt)
	}
	// 6. Generic type parameter active (e.g. inside generic body).
	if c.typeParams != nil {
		if t, ok := c.typeParams[e.Name]; ok {
			return types.TypeValue(t)
		}
	}
	c.diagAt(e, "undefined identifier %q", e.Name)
	sym := &Sym{Kind: SymVar, Name: e.Name, Var: &VarInfo{Name: e.Name, Type: types.Unknown, Mod: c.mod}, Type: types.Unknown}
	c.Info.Idents[e] = sym
	c.Info.Syms[e] = sym
	return types.Unknown
}

func (c *Checker) symType(sym *Sym) *types.Type {
	switch sym.Kind {
	case SymVar:
		if sym.Var != nil {
			return sym.Var.Type
		}
		return sym.Type
	case SymField:
		if sym.Field != nil {
			return sym.Field.Type
		}
	case SymType:
		t := sym.Type
		if t == nil && sym.TypeDef != nil {
			t = sym.TypeDef.Sem
		}
		return types.TypeValue(t)
	case SymEnumMember:
		if sym.EnumMem != nil && sym.EnumMem.Owner != nil {
			return sym.EnumMem.Owner.Sem
		}
		return sym.Type
	case SymFunc:
		if sym.Func != nil {
			return types.FuncType(paramTypeSlice(sym.Func), sym.Func.Result)
		}
	case SymModule:
		return types.Unknown
	case SymSuper:
		return sym.Type
	}
	return sym.Type
}

func paramTypeSlice(fi *FuncInfo) []*types.Type {
	out := make([]*types.Type, 0, len(fi.Params))
	for _, p := range fi.Params {
		out = append(out, p.Type)
	}
	return out
}

// ---------------------------------------------------------------------------
// Unary / Update
// ---------------------------------------------------------------------------

func (c *Checker) checkUnary(e *ast.UnaryExpr) *types.Type {
	xt := c.checkExpr(e.X, false)
	if xt == nil {
		xt = types.Unknown
	}
	switch e.Op {
	case "!":
		if xt.Kind != types.KindUnknown && !xt.IsTruthy() {
			c.diagAt(e, "operator ! requires bool or a nullable type, got %s", xt.String())
		}
		return types.Bool
	case "&":
		// Address-of: function reference or pointer creation.
		if id, ok := e.X.(*ast.Ident); ok {
			// Resolve function or method reference.
			if fi, t := c.resolveFuncRefIdent(id); fi != nil {
				c.Info.FuncRefs[e] = &FuncRefInfo{Func: fi, Type: t}
				c.Info.Types[e] = t
				return t
			}
		}
		if me, ok := e.X.(*ast.MemberExpr); ok {
			if fi := c.resolveQualifiedMethod(me.X, me); fi != nil {
				t := types.FuncType(methodTypes(fi), fi.Result)
				c.Info.FuncRefs[e] = &FuncRefInfo{Func: fi, Member: true, Recv: me.X, Type: t}
				c.Info.Types[e] = t
				return t
			}
		}
		lv := c.checkExpr(e.X, false)
		if lv == nil {
			return types.Pointer(types.Unknown)
		}
		return types.Pointer(lv)
	case "*":
		if xt.Kind != types.KindPointer {
			if xt.Kind != types.KindUnknown {
				c.diagAt(e, "cannot dereference non-pointer type %s", xt.String())
			}
			return types.Unknown
		}
		return xt.Elem
	case "+", "-":
		if xt.Kind != types.KindUnknown && !xt.IsNumeric() {
			if fi, ok := c.operatorMethod(xt, e.Op, nil); ok {
				c.Info.UnaryOps[e] = fi
				return fi.Result
			}
			c.diagAt(e, "unary %s requires a numeric type, got %s", e.Op, xt.String())
		}
		return xt
	case "~":
		if xt.Kind != types.KindUnknown && !xt.IsInteger() {
			c.diagAt(e, "operator ~ requires an integer type, got %s", xt.String())
		}
		return xt
	case "++", "--":
		lv := c.assignableExpr(e.X)
		if lv == nil {
			lv = types.Unknown
		}
		if lv.Kind != types.KindUnknown && !lv.IsNumeric() {
			c.diagAt(e, "operator %s requires a numeric type, got %s", e.Op, lv.String())
		}
		return lv
	}
	c.diagAt(e, "unknown unary operator %q", e.Op)
	return types.Unknown
}

func (c *Checker) checkUpdate(e *ast.UpdateExpr) *types.Type {
	lv := c.assignableExpr(e.X)
	if lv == nil {
		lv = types.Unknown
	}
	if lv.Kind != types.KindUnknown && !lv.IsNumeric() {
		c.diagAt(e, "operator %s requires a numeric type, got %s", e.Op, lv.String())
	}
	return lv
}

// ---------------------------------------------------------------------------
// Function references
// ---------------------------------------------------------------------------

func (c *Checker) resolveFuncRefIdent(id *ast.Ident) (*FuncInfo, *types.Type) {
	if c.mod == nil {
		return nil, nil
	}
	if fs := c.mod.Funcs[id.Name]; len(fs) > 0 {
		fi := fs[0]
		return fi, types.FuncType(methodTypes(fi), fi.Result)
	}
	if sym, ok := c.mod.Selects[id.Name]; ok && sym.Kind == SymFunc {
		fi := sym.Func
		if fi == nil && len(sym.Funcs) > 0 {
			fi = sym.Funcs[0]
		}
		if fi != nil {
			return fi, types.FuncType(methodTypes(fi), fi.Result)
		}
	}
	return nil, nil
}

func (c *Checker) resolveQualifiedMethod(x ast.Expr, me *ast.MemberExpr) *FuncInfo {
	// Class::method or Type::staticMethod.
	var td *TypeDef
	switch lhs := x.(type) {
	case *ast.Ident:
		td = c.resolveTypeByName(lhs.Name)
	case *ast.TypeExprNode:
		td = c.typeDefOf(c.resolveTypeRefIn(c.mod, lhs.Type))
	}
	if td == nil {
		return nil
	}
	if ms := c.findMethodInHierarchy(td, me.Name, c.resolveTypeArgs(me.TypeArgs)); len(ms) > 0 {
		return ms[0]
	}
	return nil
}

// ---------------------------------------------------------------------------
// Binary / Ternary / Assignment
// ---------------------------------------------------------------------------

func (c *Checker) checkBinary(e *ast.BinaryExpr) *types.Type {
	if e.Op == "??" {
		return c.checkCoalesce(e)
	}
	// `is` / `as` not present as binary in this grammar.
	lt := c.checkExpr(e.L, false)
	rt := c.checkExpr(e.R, false)
	if lt == nil {
		lt = types.Unknown
	}
	if rt == nil {
		rt = types.Unknown
	}
	if e.Op == "&&" || e.Op == "||" {
		if lt.Kind != types.KindUnknown && !lt.IsTruthy() {
			c.diagAt(e.L, "logical %s requires bool or nullable operands, got %s", e.Op, lt.String())
		}
		if rt.Kind != types.KindUnknown && !rt.IsTruthy() {
			c.diagAt(e.R, "logical %s requires bool or nullable operands, got %s", e.Op, rt.String())
		}
		return types.Bool
	}
	// Operator overloading on user-defined types.
	if lt.Kind != types.KindUnknown {
		if fi, ok := c.operatorMethod(lt, e.Op, rt); ok {
			c.Info.BinOps[e] = fi
			return fi.Result
		}
	}
	if rt.Kind != types.KindUnknown {
		if fi, ok := c.operatorMethod(rt, e.Op, lt); ok {
			// Non-member operator: L is the receiver when receiver matches R.
			c.Info.BinOps[e] = fi
			return fi.Result
		}
	}
	if lt.Kind == types.KindUnknown || rt.Kind == types.KindUnknown {
		switch e.Op {
		case "==", "!=", "<", "<=", ">", ">=", "&&", "||":
			return types.Bool
		}
		return firstKnown(lt, rt)
	}
	switch e.Op {
	case "==", "!=":
		if !c.comparable(lt, rt) {
			c.diagAt(e, "cannot compare %s and %s with %s", lt.String(), rt.String(), e.Op)
		}
		return types.Bool
	case "<", "<=", ">", ">=":
		if !c.ordered(lt, rt) {
			c.diagAt(e, "operator %s is not defined for %s and %s", e.Op, lt.String(), rt.String())
		}
		return types.Bool
	case "+":
		if lt.Kind == types.KindString && rt.Kind == types.KindString {
			return types.String
		}
		return c.arithResult(e, "+", lt, rt)
	case "-", "*", "/", "%", "&", "|", "^", "<<", ">>":
		return c.arithResult(e, e.Op, lt, rt)
	}
	c.diagAt(e, "unknown binary operator %q", e.Op)
	return types.Unknown
}

func (c *Checker) checkCoalesce(e *ast.BinaryExpr) *types.Type {
	lt := c.checkExpr(e.L, false)
	rt := c.checkExpr(e.R, false)
	if lt == nil {
		lt = types.Unknown
	}
	if rt == nil {
		rt = types.Unknown
	}
	res := rt
	switch {
	case lt.Kind == types.KindOptional:
		if types.Equal(lt.Elem, rt) {
			res = rt
		} else if rt.Kind == types.KindNil {
			res = lt.Elem
		} else {
			c.diagAt(e, "?? operands must match: %s and %s", lt.String(), rt.String())
			res = firstKnown(lt.Elem, rt)
		}
	case lt.Kind == types.KindNil:
		res = rt
	case lt.Kind == types.KindUnknown:
		res = rt
	default:
		if lt.IsReference() {
			if types.Equal(lt, rt) || rt.Kind == types.KindNil {
				res = lt
			} else {
				c.diagAt(e, "?? operands must match: %s and %s", lt.String(), rt.String())
			}
		} else {
			c.diagAt(e, "left operand of ?? must be nilable or optional, got %s", lt.String())
			res = rt
		}
	}
	if res == nil {
		res = types.Unknown
	}
	c.Info.Types[e] = res
	c.Info.Coalesce[e] = res
	return res
}

func firstKnown(a, b *types.Type) *types.Type {
	if a != nil && a.Kind != types.KindUnknown {
		return a
	}
	if b == nil {
		return types.Unknown
	}
	return b
}

func (c *Checker) arithResult(e *ast.BinaryExpr, op string, lt, rt *types.Type) *types.Type {
	if lt.Kind == types.KindString || rt.Kind == types.KindString {
		if op == "+" {
			return types.String
		}
	}
	if op == "%" || op == "&" || op == "|" || op == "^" || op == "<<" || op == ">>" {
		if op == "%" && (lt.Kind == types.KindF64 || rt.Kind == types.KindF64) {
			return types.F64
		}
		if !lt.IsInteger() || !rt.IsInteger() {
			c.diagAt(e, "operator %s requires integer operands, got %s and %s", op, lt.String(), rt.String())
		}
		return promoteInt(lt, rt)
	}
	if lt.Kind == types.KindDecimal || rt.Kind == types.KindDecimal {
		if (lt.Kind == types.KindDecimal || lt.IsInteger()) && (rt.Kind == types.KindDecimal || rt.IsInteger()) {
			return types.Decimal
		}
	}
	if !lt.IsNumeric() || !rt.IsNumeric() {
		c.diagAt(e, "operator %s is not defined for %s and %s", op, lt.String(), rt.String())
		return types.Unknown
	}
	return promoteNum(lt, rt)
}

func (c *Checker) operatorMethod(t *types.Type, op string, other *types.Type) (*FuncInfo, bool) {
	td := c.typeDefOf(t)
	if td == nil {
		return nil, false
	}
	// First try an exact operator overload `operator<op>`.
	cands := append([]*FuncInfo{}, td.Methods["operator"+op]...)
	for _, m := range cands {
		if len(m.Params) == 1 {
			if other == nil || types.Equal(m.Params[0].Type, other) || c.compatible(other, m.Params[0].Type) {
				return m, true
			}
		} else if len(m.Params) == 0 && (op == "-" || op == "+" || op == "!" || op == "~") {
			return m, true
		}
	}
	if other != nil {
		for _, m := range td.Methods["operator"+op] {
			if len(m.Params) == 1 && types.Equal(m.Params[0].Type, t) && types.Equal(other, td.Sem) {
				return m, true
			}
		}
	}
	return nil, false
}

func (c *Checker) comparable(a, b *types.Type) bool {
	if a == nil || b == nil {
		return true
	}
	if a.Kind == types.KindNil || b.Kind == types.KindNil {
		return a.IsReference() || b.IsReference() || a.Kind == types.KindUnknown || b.Kind == types.KindUnknown
	}
	if types.Equal(a, b) {
		return true
	}
	if a.Kind == types.KindUnknown || b.Kind == types.KindUnknown {
		return true
	}
	if a.IsNumeric() && b.IsNumeric() {
		return true
	}
	if a.Kind == types.KindEnum && (b.IsInteger() || b.Kind == types.KindEnum) {
		return true
	}
	if a.Kind == types.KindInterface && (b.Kind == types.KindClass || b.Kind == types.KindInterface) {
		return c.implements(b, a) || c.implements(a, b)
	}
	if b.Kind == types.KindInterface && (a.Kind == types.KindClass || a.Kind == types.KindInterface) {
		return c.implements(a, b) || c.implements(b, a)
	}
	return false
}

func (c *Checker) ordered(a, b *types.Type) bool {
	if a == nil || b == nil {
		return true
	}
	if a.Kind == types.KindUnknown || b.Kind == types.KindUnknown {
		return true
	}
	return (a.IsNumeric() && b.IsNumeric()) || (a.Kind == types.KindString && b.Kind == types.KindString) || (a.Kind == types.KindEnum && b.Kind == types.KindEnum)
}

func promoteInt(a, b *types.Type) *types.Type {
	if a == nil || a.Kind == types.KindUnknown {
		return b
	}
	if b == nil || b.Kind == types.KindUnknown {
		return a
	}
	ta, tb := intRank(a), intRank(b)
	if ta > tb {
		return a
	}
	if tb > ta {
		return b
	}
	if a.IsSigned() {
		return a
	}
	return b
}

func intRank(t *types.Type) int {
	bits := t.IntBits()
	if t.Kind == types.KindByte {
		return 8
	}
	if t.Kind == types.KindChar {
		return 16
	}
	if t.IsSigned() {
		return bits
	}
	return bits
}

func promoteNum(a, b *types.Type) *types.Type {
	if a == nil || a.Kind == types.KindUnknown {
		return b
	}
	if b == nil || b.Kind == types.KindUnknown {
		return a
	}
	if a.Kind == types.KindDecimal || b.Kind == types.KindDecimal {
		return types.Decimal
	}
	if a.Kind == types.KindF64 || b.Kind == types.KindF64 {
		return types.F64
	}
	return promoteInt(a, b)
}

func (c *Checker) checkTernary(e *ast.TernaryExpr, expected bool) *types.Type {
	ct := c.checkExpr(e.Cond, false)
	if ct != nil && !ct.IsTruthy() && ct.Kind != types.KindUnknown {
		c.diagAt(e.Cond, "ternary condition must be bool or a nullable reference, got %s", ct.String())
	}
	tt := c.checkExpr(e.Then, expected)
	et := c.checkExpr(e.Else, expected)
	if tt == nil {
		tt = types.Unknown
	}
	if et == nil {
		et = types.Unknown
	}
	if types.Equal(tt, et) {
		return tt
	}
	if tt.Kind == types.KindNil && et.IsReference() {
		return et
	}
	if et.Kind == types.KindNil && tt.IsReference() {
		return tt
	}
	if tt.Kind == types.KindUnknown {
		return et
	}
	if et.Kind == types.KindUnknown {
		return tt
	}
	if tt.IsNumeric() && et.IsNumeric() {
		return promoteNum(tt, et)
	}
	if tt.Kind == types.KindInterface && c.implements(et, tt) {
		return tt
	}
	if et.Kind == types.KindInterface && c.implements(tt, et) {
		return et
	}
	if tt.IsReference() && et.IsReference() {
		// Common base class?
		td1, td2 := c.typeDefOf(tt), c.typeDefOf(et)
		for td1 != nil && td2 != nil {
			if td1 == td2 {
				return td1.Sem
			}
			td1 = td1.Base
		}
		b1, b2 := c.typeDefOf(tt), c.typeDefOf(et)
		for b1 != nil {
			for b2 = c.typeDefOf(et); b2 != nil; b2 = b2.Base {
				if b1 == b2 {
					return b1.Sem
				}
			}
			b1 = b1.Base
		}
	}
	c.diagAt(e, "ternary branches have incompatible types %s and %s", tt.String(), et.String())
	return tt
}

func (c *Checker) checkAssign(e *ast.AssignExpr) *types.Type {
	lt := c.assignableExpr(e.L)
	if lt == nil {
		lt = types.Unknown
	}
	rt := c.checkValue(e.R, lt)
	if rt == nil {
		rt = types.Unknown
	}
	if e.Op != "=" {
		base := strings.TrimSuffix(e.Op, "=")
		if base == "+" && lt.Kind == types.KindString {
			if rt.Kind != types.KindString && rt.Kind != types.KindUnknown {
				c.diagAt(e, "operator += on string requires a string operand, got %s", rt.String())
			}
			return lt
		}
		if lt.Kind != types.KindUnknown && !lt.IsNumeric() {
			if _, ok := c.operatorMethod(lt, base, rt); !ok {
				c.diagAt(e, "compound assignment %s requires a numeric or string target, got %s", e.Op, lt.String())
			}
		} else if lt.Kind != types.KindUnknown && !lt.IsNumeric() && rt.Kind != types.KindUnknown {
			c.diagAt(e, "compound assignment %s requires a numeric target, got %s", e.Op, lt.String())
		}
		if lt.Kind != types.KindUnknown && rt.Kind != types.KindUnknown && base != "+" && !(lt.IsNumeric() && rt.IsNumeric()) {
			if _, ok := c.operatorMethod(lt, base, rt); !ok {
				c.diagAt(e, "invalid operand %s for %s", rt.String(), e.Op)
			}
		}
		return lt
	}
	if rt.Kind != types.KindNil || !lt.IsReference() {
		c.assignCheck(e.R, lt, "assignment")
	}
	return types.Void
}

// assignableExpr validates an lvalue and returns its type.
func (c *Checker) assignableExpr(node ast.Expr) *types.Type {
	if node == nil {
		return types.Unknown
	}
	t := c.checkExpr(node, false)
	switch n := node.(type) {
	case *ast.Ident:
		if sym := c.Info.Idents[n]; sym != nil {
			switch sym.Kind {
			case SymVar:
				if sym.Var != nil && sym.Var.Const {
					c.diagAt(n, "cannot assign to constant %q", n.Name)
				}
			case SymField:
				// ok
			case SymEnumMember:
				c.diagAt(n, "cannot assign to enum member %q", n.Name)
				return types.Unknown
			case SymFunc, SymType, SymModule, SymSuper:
				c.diagAt(n, "cannot assign to %q", n.Name)
				return types.Unknown
			}
		}
	case *ast.MemberExpr:
		if sym := c.Info.Members[n]; sym != nil {
			switch sym.Kind {
			case SymField:
				if sym.Field != nil && sym.Field.Owner != nil && sym.Field.Static {
					// static field assign ok
				}
			case SymMethod, SymEnumMember, SymType, SymFunc:
				c.diagAt(n, "cannot assign to %q", n.Name)
				return types.Unknown
			}
		}
	case *ast.IndexExpr:
		// ok for vectors, arrays, maps, strings? string index read-only.
		if xt := c.Info.Types[n.X]; xt != nil && xt.Kind == types.KindString {
			c.diagAt(n, "strings are immutable; index assignment is not allowed")
			return types.Unknown
		}
	case *ast.UnaryExpr:
		if n.Op != "*" {
			c.diagAt(n, "expression is not assignable")
			return types.Unknown
		}
	default:
		c.diagAt(node, "expression is not assignable")
		return types.Unknown
	}
	return t
}

func (c *Checker) assignCheck(node ast.Expr, want *types.Type, ctx string) {
	if want == nil || node == nil {
		return
	}
	got := c.checkValue(node, want)
	if got == nil {
		return
	}
	if types.Equal(got, want) || want.Kind == types.KindUnknown || got.Kind == types.KindUnknown {
		return
	}
	if got.Kind == types.KindNil {
		if !want.IsReference() && want.Kind != types.KindNil {
			c.diagAt(node, "%s: nil cannot be assigned to %s", ctx, want.String())
		}
		return
	}
	if want.Kind == types.KindPointer && got.Kind == types.KindNil {
		return
	}
	// Implicit integer widening, same-signedness.
	if got.IsNumeric() && want.IsNumeric() && c.implicitNumeric(got, want) {
		return
	}
	if got.Kind == types.KindEnum && want.IsInteger() {
		return
	}
	if got.Kind == types.KindInterface && want.IsReference() && c.implements(want, got) {
		return
	}
	if want.Kind == types.KindInterface && (got.Kind == types.KindClass || got.Kind == types.KindInterface || got.Kind == types.KindStruct) {
		if c.implements(got, want) {
			return
		}
		c.diagAt(node, "%s: type %s does not implement interface %s", ctx, got.String(), want.String())
		return
	}
	if want.Kind == types.KindOptional && types.Equal(want.Elem, got) {
		return
	}
	if got.Kind == types.KindOptional && types.Equal(got.Elem, want) {
		return
	}
	if want.Kind == types.KindPromise && types.Equal(want.Elem, got) {
		return
	}
	if want.Kind == types.KindTuple && got.Kind == types.KindTuple && len(got.TupleElems) == len(want.TupleElems) {
		ok := true
		for i := range got.TupleElems {
			if !types.Equal(got.TupleElems[i], want.TupleElems[i]) && !c.compatible(got.TupleElems[i], want.TupleElems[i]) {
				ok = false
				break
			}
		}
		if ok {
			return
		}
	}
	if got.Kind == types.KindClass && want.Kind == types.KindClass {
		if c.derivesFrom(got, want) {
			return
		}
	}
	if got.Kind == types.KindPointer && want.Kind == types.KindPointer {
		if got.Elem != nil && want.Elem != nil {
			if types.Equal(got.Elem, want.Elem) || c.derivesFrom(got.Elem, want.Elem) {
				return
			}
			if want.Elem.Kind == types.KindInterface && (got.Elem.Kind == types.KindClass || got.Elem.Kind == types.KindInterface) {
				if c.implements(got.Elem, want.Elem) {
					return
				}
			}
		}
	}
	c.diagAt(node, "%s: cannot assign %s to %s", ctx, got.String(), want.String())
}

func (c *Checker) derivesFrom(got, want *types.Type) bool {
	gt, wt := c.typeDefOf(got), c.typeDefOf(want)
	for t := gt; t != nil; t = t.Base {
		if t == wt {
			return true
		}
	}
	return false
}

// checkMemberAccess enforces public/protected/private access control for a
// member declared on owner. It returns false (and emits a diagnostic) when the
// current enclosing type is not allowed to access the member.
func (c *Checker) checkMemberAccess(node ast.Node, owner *TypeDef, access, name, kind string) bool {
	if owner == nil || access == "" || access == "public" {
		return true
	}
	allowed := false
	switch access {
	case "private":
		allowed = c.curType == owner
	case "protected":
		allowed = c.curType != nil && (c.curType == owner || c.derivesFrom(c.curType.Sem, owner.Sem))
	default:
		return true
	}
	if allowed {
		return true
	}
	if kind == "constructor" {
		c.diagAt(node, "cannot access %s constructor of class %s", access, owner.Name)
	} else {
		c.diagAt(node, "cannot access %s %s %q of class %s", access, kind, name, owner.Name)
	}
	return false
}


func (c *Checker) implicitNumeric(got, want *types.Type) bool {
	if got == nil || want == nil {
		return false
	}
	if types.Equal(got, want) {
		return true
	}
	if want.Kind == types.KindDecimal {
		return got.IsInteger() || got.Kind == types.KindF64
	}
	if want.Kind == types.KindF64 {
		return got.IsInteger() || got.Kind == types.KindF64
	}
	if got.IsInteger() && want.IsInteger() {
		if got.Kind == types.KindEnum || want.Kind == types.KindEnum {
			return got.Kind == types.KindEnum && want.Kind == types.KindEnum
		}
		gs, ws := got.IsSigned(), want.IsSigned()
		if got.Kind == types.KindByte || got.Kind == types.KindChar {
			gs = false
		}
		if want.Kind == types.KindByte || want.Kind == types.KindChar {
			ws = false
		}
		if gs != ws {
			return false
		}
		return got.IntBits() <= want.IntBits()
	}
	return false
}

func (c *Checker) compatible(src, dst *types.Type) bool {
	if src == nil || dst == nil {
		return true
	}
	if types.Equal(src, dst) {
		return true
	}
	if src.Kind == types.KindUnknown || dst.Kind == types.KindUnknown {
		return true
	}
	if src.Kind == types.KindNil && dst.IsReference() {
		return true
	}
	if src.IsNumeric() && dst.IsNumeric() {
		return c.implicitNumeric(src, dst)
	}
	if dst.Kind == types.KindInterface && c.implements(src, dst) {
		return true
	}
	if src.Kind == types.KindInterface && dst.Kind == types.KindInterface && c.implements(dst, src) {
		return true
	}
	if dst.Kind == types.KindOptional && types.Equal(dst.Elem, src) {
		return true
	}
	if src.Kind == types.KindOptional && types.Equal(src.Elem, dst) {
		return true
	}
	if src.Kind == types.KindClass && dst.Kind == types.KindClass && c.derivesFrom(src, dst) {
		return true
	}
	if src.Kind == types.KindEnum && (dst.IsInteger() || types.Equal(src, dst)) {
		return true
	}
	if src.IsReference() && dst.IsReference() {
		return types.Equal(src, dst) || c.derivesFrom(src, dst)
	}
	return false
}

// ---------------------------------------------------------------------------
// Calls
// ---------------------------------------------------------------------------

func (c *Checker) checkCall(e *ast.CallExpr) *types.Type {
	// Braced initializer call: `Point{...}`, `vector<i32>{...}`, `Counter{1}`.
	if e.Init != nil {
		return c.checkBracedCall(e)
	}
	// Direct type conversion or builtin: `i32(x)`, `string(x)`, `vector<...>`.
	if te, ok := e.Fun.(*ast.TypeExprNode); ok {
		return c.checkTypeCall(e, te.Type)
	}
	if id, ok := e.Fun.(*ast.Ident); ok {
		// Explicit generic function call `max<i32>(1, 2)`.
		if len(id.TypeArgs) > 0 {
			return c.checkGenericCall(e, id)
		}
		if id.Name == "feature" {
			return c.checkFeatureCall(e)
		}
		// Local variable holding a function / closure.
		if v := c.lookupLocal(id.Name); v != nil {
			return c.checkCallValue(e, v.Type)
		}
		// Implicit method call on this (method invoked without this.).
		if c.curType != nil && !c.isTopLevelName(id.Name) {
			if ms := c.findMethodInHierarchy(c.curType, id.Name, nil); len(ms) > 0 {
				return c.checkMethodCall(e, c.curType.Sem, ms, id.Name, true)
			}
		}
		// Builtin conversion function name like `string(x)` parsed as Ident if lowercase.
		if bt := types.Builtin(id.Name); bt != nil {
			return c.checkBuiltinOrConvert(e, bt, id.TypeArgs)
		}
		if id.Name == "sizeof" {
			return types.U128
		}
		// Free function / imported function.
		if fs := c.lookupFuncs(c.mod, id.Name); len(fs) > 0 {
			return c.checkFuncCall(e, fs, id.Name)
		}
		// Module-level variable holding a function value.
		if c.mod != nil {
			if vi, ok := c.mod.Globals[id.Name]; ok && vi != nil {
				sym := &Sym{Kind: SymVar, Name: id.Name, Var: vi, Type: vi.Type}
				c.Info.Idents[id] = sym
				c.Info.Syms[id] = sym
				return c.checkCallValue(e, vi.Type)
			}
		}
		// Name that resolves to a type (user class/struct/Error).
		if td := c.resolveTypeByName(id.Name); td != nil {
			return c.checkCtorCall(e, td)
		}
		// Field holding a function value.
		if c.curType != nil {
			if fi := findField(c.curType, id.Name); fi != nil && fi.Type != nil && fi.Type.Kind == types.KindFunc {
				return c.checkCallValue(e, fi.Type)
			}
		}
		// Builtin generic names.
		return c.checkUnknownCallIdent(e, id)
	}
	if me, ok := e.Fun.(*ast.MemberExpr); ok {
		return c.checkMemberCall(e, me)
	}
	// Fall back to checking callee expression as a value.
	ft := c.checkExpr(e.Fun, false)
	if mr, ok := e.Fun.(*ast.MemberRefExpr); ok {
		// `(obj.*ref)(args)`: preserve the referenced function type for lowers.
		c.checkExpr(mr.Ref, false)
		refT := c.Info.Types[mr.Ref]
		if refT != nil && refT.Kind == types.KindPointer && refT.Elem != nil {
			refT = refT.Elem
		}
		if refT != nil && refT.Kind == types.KindFunc {
			ft = refT
		}
	}
	return c.checkCallValue(e, ft)
}

func (c *Checker) isTopLevelName(name string) bool {
	if c.mod == nil {
		return false
	}
	if len(c.mod.Funcs[name]) > 0 {
		return true
	}
	if _, ok := c.mod.Globals[name]; ok {
		return true
	}
	if _, ok := c.mod.Types[name]; ok {
		return true
	}
	return false
}

func (c *Checker) lookupFuncs(mi *ModuleInfo, name string) []*FuncInfo {
	if mi == nil {
		return nil
	}
	if fs := mi.Funcs[name]; len(fs) > 0 {
		return fs
	}
	if sym, ok := mi.Selects[name]; ok && sym.Kind == SymFunc {
		if len(sym.Funcs) > 0 {
			return sym.Funcs
		}
		if sym.Func != nil {
			return []*FuncInfo{sym.Func}
		}
	}
	if sym := c.lookupPrelude(name); sym != nil && sym.Kind == SymFunc {
		if len(sym.Funcs) > 0 {
			return sym.Funcs
		}
		if sym.Func != nil {
			return []*FuncInfo{sym.Func}
		}
	}
	return nil
}

func (c *Checker) checkTypeCall(e *ast.CallExpr, tr *ast.TypeRef) *types.Type {
	target := c.resolveTypeRefIn(c.mod, tr)
	return c.checkBuiltinOrConvert(e, target, nil)
}

func (c *Checker) checkBracedCall(e *ast.CallExpr) *types.Type {
	// Determine the type being constructed from the callee or init type.
	td := c.resolveCalleeTypeDef(e.Fun)
	var target *types.Type
	var typeArgs []*types.Type
	// Parse explicit type args on callee.
	switch callee := e.Fun.(type) {
	case *ast.Ident:
		typeArgs = c.resolveTypeArgs(callee.TypeArgs)
	case *ast.TypeExprNode:
		target = c.resolveTypeRefIn(c.mod, callee.Type)
	case *ast.MemberExpr:
		typeArgs = c.resolveTypeArgs(callee.TypeArgs)
	}
	if len(e.TypeArgs) > 0 && len(typeArgs) == 0 {
		typeArgs = c.resolveTypeArgs(e.TypeArgs)
	}
	if target == nil && e.Init.Type != nil {
		target = c.resolveTypeRefIn(c.mod, e.Init.Type)
	}
	if target == nil && td != nil {
		if len(td.TypeParams) > 0 && len(typeArgs) >= len(td.TypeParams) {
			// Generic user type instance.
			target = c.instantiateTypeDef(td, typeArgs)
		} else {
			target = td.Sem
		}
	}
	if target == nil {
		// Builtin type name used with braces, e.g. `vector<i32>{...}` via Ident with TypeArgs.
		if id, ok := e.Fun.(*ast.Ident); ok {
			switch id.Name {
			case "vector":
				var el *types.Type = types.Unknown
				if len(typeArgs) == 1 {
					el = typeArgs[0]
				} else {
					// Infer from first element.
					if len(e.Init.Elems) > 0 {
						el = c.checkExpr(e.Init.Elems[0].Value, false)
					}
				}
				target = types.Vector(el)
			case "array":
				var el *types.Type = types.Unknown
				if len(typeArgs) >= 1 {
					el = typeArgs[0]
				}
				target = types.Array(el, len(e.Init.Elems))
			case "map":
				var kt, vt *types.Type = types.Unknown, types.Unknown
				if len(typeArgs) == 2 {
					kt, vt = typeArgs[0], typeArgs[1]
				} else if len(e.Init.Elems) > 0 {
					if inner, ok := e.Init.Elems[0].Value.(*ast.InitListExpr); ok && len(inner.Elems) == 2 {
						kt = c.checkExpr(inner.Elems[0].Value, false)
						vt = c.checkExpr(inner.Elems[1].Value, false)
					}
				}
				target = types.Map(kt, vt)
			case "set":
				var el *types.Type = types.Unknown
				if len(typeArgs) == 1 {
					el = typeArgs[0]
				} else if len(e.Init.Elems) > 0 {
					el = c.checkExpr(e.Init.Elems[0].Value, false)
				}
				target = types.Set(el)
			case "optional":
				var el *types.Type = types.Unknown
				if len(typeArgs) == 1 {
					el = typeArgs[0]
				} else if len(e.Init.Elems) > 0 {
					el = c.checkExpr(e.Init.Elems[0].Value, false)
				}
				target = types.Optional(el)
			}
		}
	}
	if target == nil {
		// Unknown callee: fall back to type check of initializer.
		t := c.checkExpr(e.Init, false)
		c.Info.Types[e] = t
		return t
	}
	// If target is a user class, resolve constructor overload with init elements.
	if td != nil && td.Kind == "class" {
		c.checkInitListWithHint(e.Init, target, td)
		// Constructor selection. Generic classes substitute type parameters first
		// so `Box<i32>{7}` matches `Box(i32)` rather than `Box(#T)`.
		ctors := td.Ctors
		if target != nil && len(target.Args) > 0 {
			ctors = c.substituteMethods(td.Ctors, target)
		}
		var ctor *FuncInfo
		argTypes := make([]*types.Type, len(e.Init.Elems))
		for i, el := range e.Init.Elems {
			argTypes[i] = c.Info.Types[el.Value]
		}
		if len(ctors) > 0 {
			var ambiguous bool
			ctor, ambiguous = c.pickOverload(ctors, argTypes, e)
			if ctor == nil && len(e.Init.Elems) == 0 {
				ctor = c.pickCtor(td, nil)
				if ctor != nil && target != nil && len(target.Args) > 0 {
					subs := c.substituteMethods([]*FuncInfo{ctor}, target)
					if len(subs) > 0 {
						ctor = subs[0]
					}
				}
			} else if ctor == nil && ambiguous {
				c.diagAt(e, "ambiguous constructor call for %s", td.Name)
			}
		}
		var instArgs []*types.Type
		if target != nil {
			instArgs = target.Args
		}
		ci := &CallInfo{Kind: CallCtor, TypeDef: td, IsCtor: true, Type: target, Args: argTypes, TypeArgs: instArgs}
		if ctor != nil {
			c.checkMemberAccess(e, ctor.Receiver, ctor.Access, td.Name, "constructor")
			ci.Func = ctor
			ci.Method = ctor
		}
		c.Info.Calls[e] = ci
		c.Info.Types[e] = target
		return target
	}
	c.Info.InitStructs[e.Init] = td
	c.checkInitListWithHint(e.Init, target, td)
	c.Info.Calls[e] = &CallInfo{Kind: CallCtor, TypeDef: td, Type: target}
	if td != nil && (td.Kind == "struct" || td.Kind == "class") {
		c.Info.Calls[e].IsCtor = true
	}
	c.Info.Types[e] = target
	return target
}

func (c *Checker) checkPromiseAll(e *ast.CallExpr) *types.Type {
	if len(e.Args) != 1 {
		c.diagAt(e, "Promise.all expects 1 argument, got %d", len(e.Args))
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		t := types.Promise(types.Vector(types.Unknown))
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "promise.all", Type: t}
		c.Info.Types[e] = t
		return t
	}
	at := c.checkExpr(e.Args[0].Value, false)
	elem := types.Unknown
	if at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray) && at.Elem != nil {
		if at.Elem.Kind == types.KindPromise && at.Elem.Elem != nil {
			elem = at.Elem.Elem
		} else {
			c.diagAt(e.Args[0].Value, "Promise.all expects vector<Promise<T>>, got %s", at.String())
		}
	} else if at != nil && at.Kind != types.KindUnknown {
		c.diagAt(e.Args[0].Value, "Promise.all expects vector<Promise<T>>, got %s", at.String())
	}
	t := types.Promise(types.Vector(elem))
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "promise.all", Args: []*types.Type{at}, Type: t}
	c.Info.Types[e] = t
	return t
}

func (c *Checker) hasRelationalOps(t *types.Type) bool {
	if t == nil {
		return false
	}
	_, lt := c.operatorMethod(t, "<", t)
	_, gt := c.operatorMethod(t, ">", t)
	return lt && gt
}

func (c *Checker) promiseTypeOf(fun ast.Expr) *types.Type {
	switch f := fun.(type) {
	case *ast.TypeExprNode:
		t := c.resolveTypeRefIn(c.mod, f.Type)
		if t != nil && t.Kind == types.KindPromise {
			return t
		}
	case *ast.Ident:
		if f.Name == "Promise" {
			if len(f.TypeArgs) == 1 {
				return types.Promise(c.resolveTypeRefIn(c.mod, f.TypeArgs[0]))
			}
			return types.Promise(types.Unknown)
		}
	}
	return nil
}

func (c *Checker) resolveCalleeTypeDef(fun ast.Expr) *TypeDef {
	switch f := fun.(type) {
	case *ast.Ident:
		return c.resolveTypeByName(f.Name)
	case *ast.TypeExprNode:
		return c.typeDefOf(c.resolveTypeRefIn(c.mod, f.Type))
	case *ast.MemberExpr:
		// module.Type
		if id, ok := f.X.(*ast.Ident); ok && c.mod != nil {
			if md, ok := c.mod.Aliases[id.Name]; ok {
				if td, ok := md.Types[f.Name]; ok {
					return td
				}
			}
			if td := c.resolveTypeByName(id.Name); td != nil && td.Kind == "enum" {
				return td
			}
		}
	}
	return nil
}

func (c *Checker) instantiateTypeDef(td *TypeDef, args []*types.Type) *types.Type {
	key := td.Name
	if td.Mod != nil {
		key = td.Mod.Name + "." + td.Name
	}
	for _, a := range args {
		key += "<" + a.String() + ">"
	}
	if t, ok := c.typeInst[key]; ok {
		return t
	}
	inst := &types.Type{Kind: td.Sem.Kind, Name: td.Name, Args: args, Decl: td.Class, DeclType: td, GenericOf: td.Name}
	c.instantiateFields(td, inst, args)
	c.typeInst[key] = inst
	return inst
}

func (c *Checker) resolveTypeArgs(refs []*ast.TypeRef) []*types.Type {
	var out []*types.Type
	for _, r := range refs {
		out = append(out, c.resolveTypeRefIn(c.mod, r))
	}
	return out
}

func (c *Checker) checkInitList(e *ast.InitListExpr, hint *types.Type) *types.Type {
	return c.checkInitListWithHint(e, hint, c.typeDefOf(hint))
}

func (c *Checker) checkInitListWithHint(e *ast.InitListExpr, hint *types.Type, td *TypeDef) *types.Type {
	if e == nil {
		return types.Unknown
	}
	t := hint
	if e.Type != nil {
		explicit := c.resolveTypeRefIn(c.mod, e.Type)
		if explicit != nil && explicit.Kind != types.KindUnknown {
			t = explicit
			td = c.typeDefOf(t)
		}
	} else if t == nil {
		t = types.Unknown
	}
	// If no hint, infer from elements as a tuple or vector.
	if t == nil || t.Kind == types.KindUnknown {
		var elems []*types.Type
		for _, el := range e.Elems {
			et := c.checkExpr(el.Value, false)
			elems = append(elems, et)
		}
		res := types.Tuple(elems)
		if len(elems) > 0 {
			// Single-element list in expression position behaves as vector? Keep tuple.
			if allSame(elems) {
				res = types.Tuple(elems)
			}
		}
		c.Info.Types[e] = res
		c.Info.InitTypes[e] = res
		return res
	}
	c.Info.Types[e] = t
	c.Info.InitTypes[e] = t
	if td != nil {
		c.Info.InitStructs[e] = td
	}
	switch t.Kind {
	case types.KindVector, types.KindSet, types.KindArray, types.KindOptional:
		elemT := t.Elem
		for i, el := range e.Elems {
			if el.Spread {
				st := c.checkExpr(el.Value, false)
				if st != nil && st.Kind != types.KindVector && st.Kind != types.KindArray && st.Kind != types.KindUnknown && st.Kind != types.KindSet {
					c.diagAt(el.Value, "spread element must be a vector or array, got %s", st.String())
				}
				continue
			}
			if t.Kind == types.KindArray && td != nil {
				// treated below
			}
			var et *types.Type
			if inner, ok := el.Value.(*ast.InitListExpr); ok && elemT != nil && elemT.Kind != types.KindUnknown {
				// Propagate the element type hint so nested literals such as
				// `vector<vector<i32>> v = {{1, 2}, {3}}` type-check per element.
				et = c.checkInitList(inner, elemT)
			} else {
				et = c.checkExpr(el.Value, elemT != nil)
			}
			if t.Kind == types.KindOptional && i > 0 {
				c.diagAt(el.Value, "optional can hold at most one value")
			}
			if elemT != nil && elemT.Kind == types.KindUnknown && et != nil && et.Kind != types.KindUnknown {
				elemT = et
			} else if elemT != nil && et != nil {
				c.assignCheck(el.Value, elemT, "container element")
			}
		}
		if t.Kind == types.KindVector && t.Elem.Kind == types.KindUnknown && elemT != nil && elemT.Kind != types.KindUnknown {
			nt := types.Vector(elemT)
			c.Info.Types[e] = nt
			c.Info.InitTypes[e] = nt
			return nt
		}
		if t.Kind == types.KindArray && t.ArrayLen == 0 {
			nt := types.Array(elemT, len(e.Elems))
			c.Info.Types[e] = nt
			c.Info.InitTypes[e] = nt
			return nt
		}
		if t.Kind == types.KindArray && t.ArrayLen != len(e.Elems) {
			c.diagAt(e, "array initializer has %d elements, expected %d", len(e.Elems), t.ArrayLen)
		}
	case types.KindMap:
		for _, el := range e.Elems {
			inner, ok := el.Value.(*ast.InitListExpr)
			if ok && len(inner.Elems) == 2 {
				kt := c.checkExpr(inner.Elems[0].Value, t.Key != nil)
				vt := c.checkExpr(inner.Elems[1].Value, t.Val != nil)
				if t.Key != nil && t.Key.Kind != types.KindUnknown {
					c.assignCheck(inner.Elems[0].Value, t.Key, "map key")
				}
				if t.Val != nil && t.Val.Kind != types.KindUnknown {
					c.assignCheck(inner.Elems[1].Value, t.Val, "map value")
				}
				c.Info.Types[inner] = types.Tuple([]*types.Type{kt, vt})
				c.Info.InitTypes[inner] = types.Tuple([]*types.Type{kt, vt})
				continue
			}
			c.checkExpr(el.Value, false)
		}
	case types.KindStruct, types.KindClass:
		fields := c.orderedFieldsForInit(td)
		// If any element is a named call-arg? Parser CallArg.Name reserved; InitElem has no name.
		// Match positionally first; if braced nested, still position.
		if td != nil && len(td.TypeParams) > 0 && len(t.Args) > 0 {
			// substitute fields using instance fields already in t.Fields
		}
		if len(e.Elems) == 1 && len(fields) > 1 {
			// Possibly copy constructor / single argument ctor handled as braced call earlier.
		}
		if len(e.Elems) != len(fields) && !(td != nil && len(td.Ctors) > 0) && len(td.TypeParams) == 0 {
			c.diagAt(e, "initializer for %s has %d values, expected %d fields", t.Name, len(e.Elems), len(fields))
		}
		for i, el := range e.Elems {
			ft := types.Unknown
			if td != nil && len(td.TypeParams) > 0 {
				if i < len(t.Fields) {
					ft = t.Fields[i].Type
				}
			} else if i < len(fields) {
				ft = fields[i].Type
			}
			c.checkExpr(el.Value, ft != nil && ft.Kind != types.KindUnknown)
			if ft != nil && ft.Kind != types.KindUnknown {
				c.assignCheck(el.Value, ft, "field "+fieldName(fields, i))
			}
		}
	default:
		for _, el := range e.Elems {
			c.checkExpr(el.Value, false)
		}
	}
	return t
}

func fieldName(fields []*FieldInfo, i int) string {
	if i < len(fields) && fields[i] != nil {
		return fields[i].Name
	}
	return ""
}

func allSame(ts []*types.Type) bool {
	for i := 1; i < len(ts); i++ {
		if !types.Equal(ts[0], ts[i]) {
			return false
		}
	}
	return true
}

func (c *Checker) orderedFieldsForInit(td *TypeDef) []*FieldInfo {
	if td == nil {
		return nil
	}
	return td.AllFields
}

func (c *Checker) checkUnknownCallIdent(e *ast.CallExpr, id *ast.Ident) *types.Type {
	// Unknown callee: check args and fail with a diagnostic.
	for _, a := range e.Args {
		c.checkExpr(a.Value, false)
	}
	c.diagAt(id, "undefined function %q", id.Name)
	c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
	c.Info.Types[e] = types.Unknown
	return types.Unknown
}

func (c *Checker) checkGenericCall(e *ast.CallExpr, id *ast.Ident) *types.Type {
	typeArgs := c.resolveTypeArgs(id.TypeArgs)
	// User generic function?
	if c.mod != nil {
		fs := c.mod.Funcs[id.Name]
		if len(fs) > 0 {
			return c.checkGenericFuncCall(e, fs, typeArgs, id.Name)
		}
		if sym, ok := c.mod.Selects[id.Name]; ok && sym.Kind == SymFunc {
			if len(sym.Funcs) > 0 {
				return c.checkGenericFuncCall(e, sym.Funcs, typeArgs, id.Name)
			}
			if sym.Func != nil {
				return c.checkGenericFuncCall(e, []*FuncInfo{sym.Func}, typeArgs, id.Name)
			}
		}
		if sym := c.lookupPrelude(id.Name); sym != nil && sym.Kind == SymFunc {
			if len(sym.Funcs) > 0 {
				return c.checkGenericFuncCall(e, sym.Funcs, typeArgs, id.Name)
			}
			if sym.Func != nil {
				return c.checkGenericFuncCall(e, []*FuncInfo{sym.Func}, typeArgs, id.Name)
			}
		}
	}
	// Builtin generic type construction e.g. vector<i32>(...) unusual.
	if bt := types.Builtin(id.Name); bt != nil {
		return c.checkBuiltinOrConvert(e, bt, id.TypeArgs)
	}
	// Generic type constructor call: Box<i32>().
	if td := c.resolveTypeByName(id.Name); td != nil && td.Kind != "enum" {
		return c.checkCtorCall(e, td)
	}
	// Method on `this` with explicit type args.
	if c.curType != nil {
		if ms := c.findMethodInHierarchy(c.curType, id.Name, c.resolveTypeArgs(id.TypeArgs)); len(ms) > 0 {
			return c.checkMethodCall(e, c.curType.Sem, ms, id.Name, true)
		}
	}
	for _, a := range e.Args {
		c.checkExpr(a.Value, false)
	}
	c.diagAt(id, "undefined generic function %q", id.Name)
	return types.Unknown
}

func (c *Checker) checkGenericFuncCall(e *ast.CallExpr, fs []*FuncInfo, typeArgs []*types.Type, name string) *types.Type {
	// Select the generic declaration (overloads with matching arity preferred).
	fi := fs[0]
	for _, cand := range fs {
		if cand != nil && cand.Decl != nil && len(cand.Decl.TypeParams) > 0 && len(e.Args) == len(cand.Params) {
			fi = cand
			break
		}
	}
	if fi == nil || fi.Decl == nil || len(fi.Decl.TypeParams) == 0 {
		return c.checkFuncCall(e, fs, name)
	}
	// Check arguments against the unsubstituted signature; infer missing
	// explicit type arguments from actual argument types.
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		if a.Spread && at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray) {
			at = at.Elem
		}
		argTypes = append(argTypes, at)
	}
	if len(typeArgs) == 0 {
		subst := map[string]*types.Type{}
		for i, p := range fi.Params {
			if i >= len(argTypes) {
				break
			}
			collectTypeSubst(p.Type, argTypes[i], subst)
		}
		for _, tp := range fi.Decl.TypeParams {
			if at, ok := subst[tp.Name]; ok {
				typeArgs = append(typeArgs, at)
			} else {
				typeArgs = append(typeArgs, types.Unknown)
			}
		}
	}
	if len(typeArgs) != len(fi.Decl.TypeParams) {
		c.diagAt(e, "generic function %q expects %d type arguments, got %d", name, len(fi.Decl.TypeParams), len(typeArgs))
	}
	subst := map[string]*types.Type{}
	for i, tp := range fi.Decl.TypeParams {
		if i < len(typeArgs) {
			subst[tp.Name] = typeArgs[i]
		}
	}
	// Substitute parameter types before checking arguments.
	if len(subst) > 0 {
		concrete := *fi
		concrete.Params = make([]ParamInfo, len(fi.Params))
		for i, p := range fi.Params {
			concrete.Params[i] = p
			concrete.Params[i].Type = substituteTypeVars(p.Type, subst)
			concrete.Params[i].ElemType = substituteTypeVars(p.ElemType, subst)
		}
		concrete.Result = substituteTypeVars(fi.Result, subst)
		concrete.GenericOrigin = fi
		concrete.TypeArgs = typeArgs
		fi = &concrete
	}
	// typeArgs may have been inferred above; make sure GenericOrigin is set even
	// when no substitution map was needed.
	if fi.GenericOrigin == nil && len(fi.Decl.TypeParams) > 0 {
		concrete := *fi
		concrete.GenericOrigin = fi
		concrete.TypeArgs = typeArgs
		fi = &concrete
	}
	c.checkArgsWithTypes(e, fi, argTypes)
	// Constraint validation (inline bounds + where clause).
	tps := make([]ast.TypeParam, len(fi.Decl.TypeParams))
	for i, tp := range fi.Decl.TypeParams {
		tps[i] = tp
		if len(fi.Decl.Where[tp.Name]) > 0 {
			tps[i].Constraints = append(append([]string{}, tp.Constraints...), fi.Decl.Where[tp.Name]...)
		}
	}
	c.checkTypeConstraints(tps, typeArgs, e)
	res := fi.Result
	c.Info.Calls[e] = &CallInfo{Kind: CallFree, Func: fi, TypeArgs: typeArgs, Args: argTypes, Type: res}
	c.Info.Types[e] = res
	return res
}

// checkTypeConstraints verifies built-in where constraints against the
// concrete type arguments at an instantiation site.
func (c *Checker) checkTypeConstraints(tps []ast.TypeParam, args []*types.Type, node ast.Node) {
	for i, tp := range tps {
		if i >= len(args) || args[i] == nil {
			continue
		}
		for _, con := range tp.Constraints {
			if !c.satisfiesConstraint(args[i], con) {
				c.diagAt(node, "type %s does not satisfy constraint %s for type parameter %s", args[i].String(), con, tp.Name)
			}
		}
	}
}

// satisfiesConstraint reports whether `t` satisfies the built-in constraint.
// User-defined constraints name an interface the type must implement.
func (c *Checker) satisfiesConstraint(t *types.Type, con string) bool {
	if t == nil || t.Kind == types.KindUnknown {
		return true
	}
	switch con {
	case "Numeric":
		return t.Kind == types.KindInt || t.Kind == types.KindF64 || t.Kind == types.KindDecimal || t.Kind == types.KindByte || t.Kind == types.KindUint
	case "Comparable":
		switch t.Kind {
		case types.KindInt, types.KindUint, types.KindByte, types.KindF64,
			types.KindChar, types.KindString, types.KindDecimal, types.KindEnum:
			return true
		}
		if c.hasRelationalOps(t) {
			return true
		}
		td := c.typeDefOf(t)
		if td != nil {
			for _, it := range td.Interfaces {
				if it.Name == con {
					return true
				}
			}
		}
		return false
	case "Equatable", "Hashable":
		switch t.Kind {
		case types.KindInt, types.KindUint, types.KindByte, types.KindF64, types.KindBool,
			types.KindChar, types.KindString, types.KindDecimal, types.KindEnum:
			return true
		}
		// Same-type == is defined for structs/classes (reference identity / field identity).
		if t.Kind == types.KindStruct || t.Kind == types.KindClass {
			return true
		}
		td := c.typeDefOf(t)
		if td != nil {
			for _, it := range td.Interfaces {
				if it.Name == con {
					return true
				}
			}
		}
		return false
	}
	// User-defined interface constraint.
	if td := c.typeDefOf(t); td != nil {
		for _, it := range td.Interfaces {
			if it.Name == con {
				return true
			}
		}
		if t.Kind == types.KindClass || t.Kind == types.KindStruct {
			for _, m := range c.findMethodInHierarchy(td, "equals", nil) {
				_ = m
				return true
			}
		}
	}
	return false
}

func (c *Checker) checkFuncCall(e *ast.CallExpr, fs []*FuncInfo, name string) *types.Type {
	// Collect actual arg types (except spread; spread passes container elem type).
	var argTypes []*types.Type
	for _, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		if a.Spread {
			if at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray || at.Kind == types.KindSet) {
				argTypes = append(argTypes, at.Elem)
			} else if at != nil && at.Kind == types.KindString {
				argTypes = append(argTypes, types.Char)
			} else {
				argTypes = append(argTypes, types.Unknown)
			}
			continue
		}
		argTypes = append(argTypes, at)
	}
	fi, ambiguous := c.pickOverload(fs, argTypes, e)
	if fi == nil {
		if ambiguous {
			c.diagAt(e, "ambiguous call to overloaded function %q", name)
		} else {
			c.diagAt(e, "no matching overload for %q with argument types (%s)", name, joinTypes(argTypes))
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
		return types.Unknown
	}
	if fi != nil && fi.Decl != nil && len(fi.Decl.TypeParams) > 0 {
		// Implicit generic call: `max(3.5, 2.5)` infers T from the arguments.
		if cf, typeArgs := c.concretizeGeneric(fi, nil, argTypes, e, name); cf != nil {
			fi = cf
			c.checkArgsWithTypes(e, fi, argTypes)
			res := fi.Result
			if res == nil {
				res = types.Void
			}
			c.Info.Calls[e] = &CallInfo{Kind: CallFree, Func: fi, Args: argTypes, TypeArgs: typeArgs, Type: res, Variadic: fi.Variadic}
			c.Info.Types[e] = res
			return res
		}
	}
	c.checkArgsWithTypes(e, fi, argTypes)
	res := fi.Result
	if res == nil {
		res = types.Void
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallFree, Func: fi, Args: argTypes, Type: res, Variadic: fi.Variadic}
	return res
}

// concretizeGeneric infers/validates type arguments for a generic function
// call, substitutes parameter/result types, checks constraints and returns the
// concrete FuncInfo clone plus the resolved type arguments.
func (c *Checker) concretizeGeneric(fi *FuncInfo, typeArgs []*types.Type, argTypes []*types.Type, e *ast.CallExpr, name string) (*FuncInfo, []*types.Type) {
	if fi == nil || fi.Decl == nil || len(fi.Decl.TypeParams) == 0 {
		return fi, typeArgs
	}
	if len(typeArgs) == 0 {
		subst := map[string]*types.Type{}
		for i, p := range fi.Params {
			if i >= len(argTypes) {
				break
			}
			collectTypeSubst(p.Type, argTypes[i], subst)
		}
		for _, tp := range fi.Decl.TypeParams {
			if at, ok := subst[tp.Name]; ok {
				typeArgs = append(typeArgs, at)
			} else {
				typeArgs = append(typeArgs, types.Unknown)
			}
		}
	}
	if len(typeArgs) != len(fi.Decl.TypeParams) {
		c.diagAt(e, "generic function %q expects %d type arguments, got %d", name, len(fi.Decl.TypeParams), len(typeArgs))
	}
	subst := map[string]*types.Type{}
	for i, tp := range fi.Decl.TypeParams {
		if i < len(typeArgs) {
			subst[tp.Name] = typeArgs[i]
		}
	}
	concrete := *fi
	concrete.Params = make([]ParamInfo, len(fi.Params))
	for i, p := range fi.Params {
		concrete.Params[i] = p
		concrete.Params[i].Type = substituteTypeVars(p.Type, subst)
		concrete.Params[i].ElemType = substituteTypeVars(p.ElemType, subst)
	}
	concrete.Result = substituteTypeVars(fi.Result, subst)
	concrete.GenericOrigin = fi
	concrete.TypeArgs = typeArgs
	// Constraint validation (inline bounds + where clause).
	tps := make([]ast.TypeParam, len(fi.Decl.TypeParams))
	for i, tp := range fi.Decl.TypeParams {
		tps[i] = tp
		if len(fi.Decl.Where[tp.Name]) > 0 {
			tps[i].Constraints = append(append([]string{}, tp.Constraints...), fi.Decl.Where[tp.Name]...)
		}
	}
	c.checkTypeConstraints(tps, typeArgs, e)
	return &concrete, typeArgs
}

func joinTypes(ts []*types.Type) string {
	var parts []string
	for _, t := range ts {
		if t == nil {
			parts = append(parts, "unknown")
		} else {
			parts = append(parts, t.String())
		}
	}
	return strings.Join(parts, ", ")
}

// collectTypeSubst records type-parameter bindings by matching a parameter
// type against an argument type, including nested shapes and #T placeholders
// that appear while checking an uninstantiated generic body.
func collectTypeSubst(p *types.Type, a *types.Type, subst map[string]*types.Type) {
	if p == nil || a == nil {
		return
	}
	if a.Kind == types.KindUnknown && !strings.HasPrefix(a.Name, "#") {
		return
	}
	if p.Kind == types.KindUnknown && strings.HasPrefix(p.Name, "#") {
		tn := strings.TrimPrefix(p.Name, "#")
		if _, ok := subst[tn]; !ok {
			subst[tn] = a
		}
		return
	}
	switch p.Kind {
	case types.KindVector, types.KindArray, types.KindSet, types.KindOptional, types.KindPromise, types.KindPointer:
		if a.Elem != nil {
			collectTypeSubst(p.Elem, a.Elem, subst)
		}
	case types.KindMap:
		if a.Key != nil {
			collectTypeSubst(p.Key, a.Key, subst)
		}
		if a.Val != nil {
			collectTypeSubst(p.Val, a.Val, subst)
		}
	}
}

func (c *Checker) checkArgsAgainst(e *ast.CallExpr, fi *FuncInfo, _ []*types.Type) {
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		argTypes = append(argTypes, c.checkExpr(a.Value, false))
	}
	c.checkArgsWithTypes(e, fi, argTypes)
}

func (c *Checker) checkArgsWithTypes(e *ast.CallExpr, fi *FuncInfo, argTypes []*types.Type) {
	fixed := len(fi.Params)
	if fi.Variadic && fixed > 0 {
		fixed--
	}
	hasSpread := false
	for _, a := range e.Args {
		if a.Spread {
			hasSpread = true
		}
	}
	if !hasSpread {
		if fi.Variadic {
			if len(e.Args) < fixed {
				c.diagAt(e, "expected at least %d arguments, got %d", fixed, len(e.Args))
			}
		} else if len(e.Args) != len(fi.Params) {
			minArgs := len(fi.Params)
			if fi.Decl != nil {
				for minArgs > 0 && minArgs-1 < len(fi.Decl.Params) && fi.Decl.Params[minArgs-1].Default != nil {
					minArgs--
				}
			}
			if len(e.Args) < minArgs || len(e.Args) > len(fi.Params) {
				c.diagAt(e, "expected %d arguments, got %d", len(fi.Params), len(e.Args))
			} else if fi.Decl != nil {
				for i := len(e.Args); i < len(fi.Decl.Params); i++ {
					if fi.Decl.Params[i].Default != nil {
						c.checkExpr(fi.Decl.Params[i].Default, false)
					}
				}
			}
		}
	}
	for i, a := range e.Args {
		var want *types.Type
		if a.Spread {
			if fi.Variadic && i >= fixed {
				want = types.Vector(fi.Params[fixed].ElemType)
			} else if i < len(fi.Params) {
				if i == len(fi.Params)-1 && fi.Variadic {
					want = types.Vector(fi.Params[i].ElemType)
				} else {
					want = fi.Params[i].Type
				}
			}
			et := c.Info.Types[a.Value]
			if et != nil && (et.Kind == types.KindVector || et.Kind == types.KindArray) {
				if want != nil && want.Kind == types.KindVector && want.Elem != nil && want.Elem.Kind != types.KindUnknown {
					if !types.Equal(et.Elem, want.Elem) && !c.compatible(et.Elem, want.Elem) {
						c.diagAt(a.Value, "spread argument element type %s does not match %s", et.Elem.String(), want.Elem.String())
					}
				}
			}
			continue
		}
		if fi.Variadic && i >= fixed {
			want = fi.Params[fixed].ElemType
		} else if i < len(fi.Params) {
			want = fi.Params[i].Type
		}
		if want == nil || want.Kind == types.KindUnknown {
			continue
		}
		if e.Args[i].Value != nil {
			c.assignCheck(e.Args[i].Value, want, "argument "+strconv.Itoa(i+1))
		}
	}
}

// pickOverload selects the best overload. Returns (nil, true) on ambiguity.
func (c *Checker) pickOverload(fs []*FuncInfo, argTypes []*types.Type, call *ast.CallExpr) (*FuncInfo, bool) {
	if len(fs) == 1 {
		return fs[0], false
	}
	type cand struct {
		fi    *FuncInfo
		score int
		ok    bool
	}
	var best *FuncInfo
	bestScore := -1 << 30
	tie := false
	for _, fi := range fs {
		score := 0
		ok := true
		fixed := len(fi.Params)
		if fi.Variadic {
			fixed--
		}
		if call != nil {
			// Do not fail arity here for spread calls; trust single candidate.
			hasSpread := false
			for _, a := range call.Args {
				if a.Spread {
					hasSpread = true
				}
			}
			if !hasSpread {
				if fi.Variadic {
					if len(call.Args) < fixed {
						ok = false
					}
				} else {
					minArgs := len(fi.Params)
					if fi.Decl != nil {
						for minArgs > 0 && minArgs-1 < len(fi.Decl.Params) && fi.Decl.Params[minArgs-1].Default != nil {
							minArgs--
						}
					}
					if len(call.Args) < minArgs || len(call.Args) > len(fi.Params) {
						ok = false
					}
				}
			}
		}
		if !ok {
			continue
		}
		for i, at := range argTypes {
			var pt *types.Type
			if fi.Variadic && i >= fixed {
				pt = fi.Params[fixed].ElemType
			} else if i < len(fi.Params) {
				pt = fi.Params[i].Type
			}
			if pt == nil || pt.Kind == types.KindUnknown {
				score += 1
				continue
			}
			if at == nil || at.Kind == types.KindUnknown {
				score += 1
				continue
			}
			if types.Equal(at, pt) {
				score += 4
			} else if c.compatible(at, pt) {
				score += 2
			} else {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		// Prefer non-variadic when exact.
		if fi.Variadic {
			score -= 1
		}
		if score > bestScore {
			bestScore = score
			best = fi
			tie = false
		} else if score == bestScore {
			tie = true
		}
	}
	if best == nil && len(fs) > 0 {
		// Fall back to single candidate if only one exists even if arity unknown.
		if len(fs) == 1 {
			return fs[0], false
		}
		return nil, false
	}
	return best, tie && bestScore < 4
}

func (c *Checker) checkMethodCall(e *ast.CallExpr, recvT *types.Type, ms []*FuncInfo, name string, implicitThis bool) *types.Type {
	if recvT == nil {
		recvT = types.Unknown
	}
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		if a.Spread && at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray) {
			at = at.Elem
		}
		argTypes = append(argTypes, at)
	}
	fi, ambiguous := c.pickOverload(ms, argTypes, e)
	if fi == nil {
		if ambiguous {
			c.diagAt(e, "ambiguous call to method %q", name)
		} else {
			c.diagAt(e, "no matching overload for method %q with argument types (%s)", name, joinTypes(argTypes))
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
		return types.Unknown
	}
	c.checkMemberAccess(e, fi.Receiver, fi.Access, name, "method")
	c.checkArgsWithTypes(e, fi, argTypes)
	res := fi.Result
	if fi.IsCtor {
		res = recvT
	}
	var recvExpr ast.Expr
	if me, ok := e.Fun.(*ast.MemberExpr); ok {
		recvExpr = me.X
	}
	c.Info.Calls[e] = &CallInfo{
		Kind:     CallMethod,
		Method:   fi,
		Func:     fi,
		RecvExpr: recvExpr,
		RecvType: recvT,
		Args:     argTypes,
		TypeArgs: fi.TypeArgs,
		Type:     res,
		Variadic: fi.Variadic,
	}
	return res
}

func (c *Checker) checkMemberCall(e *ast.CallExpr, me *ast.MemberExpr) *types.Type {
	res := c.checkMemberCallRaw(e, me)
	if me.Optional {
		if ci := c.Info.Calls[e]; ci != nil && (ci.Kind == CallMethod || ci.Kind == CallBuiltin || ci.Kind == CallFuncValue) {
			ci.OptionalChain = true
		}
		res = wrapOptionalResult(res)
		c.Info.Types[e] = res
	}
	return res
}

func (c *Checker) checkMemberCallRaw(e *ast.CallExpr, me *ast.MemberExpr) *types.Type {
	// Module-qualified function call: `mod.fn(...)` / `mod::fn(...)`.
	if id, ok := me.X.(*ast.Ident); ok && c.mod != nil {
		if md, ok := c.mod.Aliases[id.Name]; ok {
			return c.checkModuleCall(e, me, md)
		}
	}
	// Promise.all(vector<Promise<T>>) -> Promise<vector<T>>
	if me.Name == "all" {
		if id, ok := me.X.(*ast.Ident); ok && id.Name == "Promise" {
			return c.checkPromiseAll(e)
		}
		if te, ok := me.X.(*ast.TypeExprNode); ok && te.Type != nil && te.Type.Name == "Promise" && len(te.Type.Args) == 0 {
			return c.checkPromiseAll(e)
		}
	}
	// Promise<T>.resolve / Promise<T>.reject as static factories.
	if pt := c.promiseTypeOf(me.X); pt != nil && (me.Name == "resolve" || me.Name == "reject") {
		elem := pt.Elem
		if elem == nil {
			elem = types.Unknown
		}
		argTypes := make([]*types.Type, 0, len(e.Args))
		for _, a := range e.Args {
			argTypes = append(argTypes, c.checkExpr(a.Value, false))
		}
		if me.Name == "resolve" {
			if elem.Kind == types.KindVoid {
				if len(e.Args) != 0 {
					c.diagAt(e, "Promise<void>.resolve expects 0 arguments, got %d", len(e.Args))
				}
			} else if len(e.Args) != 1 {
				c.diagAt(e, "Promise.resolve expects 1 argument, got %d", len(e.Args))
			} else {
				c.assignCheck(e.Args[0].Value, elem, "Promise.resolve argument")
			}
		} else if len(e.Args) != 1 {
			c.diagAt(e, "Promise.reject expects 1 argument, got %d", len(e.Args))
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "promise." + me.Name, RecvExpr: me.X, RecvType: pt, Args: argTypes, Type: pt}
		c.Info.Types[e] = pt
		return pt
	}
	// Enum type static method: `Color.name()`.
	if td := c.resolveCalleeTypeDef(me.X); td != nil && td.Kind == "enum" && me.Name == "name" {
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		if len(e.Args) != 0 {
			c.diagAt(e, "enum type name() expects 0 arguments")
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "enum.type_name", RecvExpr: me.X, TypeDef: td, Type: types.String}
		c.Info.Types[e] = types.String
		return types.String
	}
	// Type-qualified static method or constructor: `Counter::create()` / `Color.Red`.
	if td := c.resolveCalleeTypeDef(me.X); td != nil && td.Kind != "enum" {
		// Static method.
		if ms := c.findMethodInHierarchy(td, me.Name, c.resolveTypeArgs(me.TypeArgs)); len(ms) > 0 {
			recvT := td.Sem
			if len(me.TypeArgs) > 0 {
				recvT = c.instantiateTypeDef(td, c.resolveTypeArgs(me.TypeArgs))
			}
			return c.checkStaticMethodCall(e, recvT, td, ms, me.Name)
		}
		// Enum-like static field access?
	}
	recvT := c.checkExpr(me.X, false)
	if recvT == nil {
		recvT = types.Unknown
	}
	// Auto-dereference pointers for method calls.
	if recvT.Kind == types.KindPointer && recvT.Elem != nil {
		recvT = recvT.Elem
	}
	// Optional<T> implicit unwrap on call in condition? e.g. opt.value() should be on optional.
	// `unknown` operations: is<T>(), as<T>().
	if len(me.TypeArgs) > 0 && (me.Name == "is" || me.Name == "as") {
		return c.checkIsAs(e, me, recvT)
	}
	if recvT.Kind == types.KindOptional && me.Name != "has_value" && me.Name != "value" && me.Name != "value_or" && me.Name != "to_string" {
		// Try optional method first, otherwise unwrap.
		if ms := c.optionalMethod(me.Name); ms != nil {
			return c.checkMethodCall(e, recvT, ms, me.Name, false)
		}
		recvT = recvT.Elem
	}
	if me.Name == "is" || me.Name == "as" {
		return c.checkIsAs(e, me, recvT)
	}
	// Builtin container/string method.
	if bi := c.builtinMethod(recvT, me.Name, me.TypeArgs); bi != nil {
		return c.checkBuiltinMethodCall(e, me, recvT, bi)
	}
	// Class / struct method.
	if td := c.typeDefOf(recvT); td != nil {
		// Generic instance: substitute type variables in method signature copy.
		if ms := c.findMethodInHierarchy(td, me.Name, c.resolveTypeArgs(me.TypeArgs)); len(ms) > 0 {
			ms = c.substituteMethods(ms, recvT)
			return c.checkMethodCall(e, recvT, ms, me.Name, false)
		}
		// Field holding a function/closure.
		if fi := findField(td, me.Name); fi != nil && fi.Type != nil && (fi.Type.Kind == types.KindFunc) {
			ft := c.checkExpr(me, false)
			return c.checkCallValue(e, ft)
		}
		if sf := findStaticField(td, me.Name); sf != nil {
			c.diagAt(e, "%q is a static field of %s, not a method", me.Name, td.Name)
			return types.Unknown
		}
	}
	if recvT.Kind == types.KindUnknown {
		// Unknown receiver: dynamic dispatch; return unknown.
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, RecvType: recvT, Type: types.Unknown}
		return types.Unknown
	}
	// Could be a generic method whose TypeArgs identify the receiver? No.
	c.diagAt(me, "type %s has no method %q", recvT.String(), me.Name)
	for _, a := range e.Args {
		c.checkExpr(a.Value, false)
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
	return types.Unknown
}

func (c *Checker) substituteMethods(ms []*FuncInfo, recvT *types.Type) []*FuncInfo {
	if recvT == nil || len(recvT.Args) == 0 {
		return ms
	}
	td := c.typeDefOf(recvT)
	if td == nil || len(td.TypeParams) == 0 {
		return ms
	}
	subst := map[string]*types.Type{}
	for i, tp := range td.TypeParams {
		if i < len(recvT.Args) {
			subst[tp.Name] = recvT.Args[i]
		}
	}
	var out []*FuncInfo
	for _, m := range ms {
		nf := *m
		nf.Params = make([]ParamInfo, len(m.Params))
		for i, p := range m.Params {
			nf.Params[i] = p
			nf.Params[i].Type = substituteTypeVars(p.Type, subst)
			nf.Params[i].ElemType = substituteTypeVars(p.ElemType, subst)
		}
		nf.Result = substituteTypeVars(m.Result, subst)
		nf.TypeParams = nil
		// Keep the original declaration pointer but tag this copy with the
		// concrete type arguments so codegen emits/finds the specialized body.
		nf.TypeArgs = recvT.Args
		nf.GenericOrigin = m
		out = append(out, &nf)
	}
	return out
}

func (c *Checker) checkStaticMethodCall(e *ast.CallExpr, recvT *types.Type, td *TypeDef, ms []*FuncInfo, name string) *types.Type {
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		if a.Spread && at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray) {
			at = at.Elem
		}
		argTypes = append(argTypes, at)
	}
	fi, _ := c.pickOverload(ms, argTypes, e)
	if fi == nil {
		c.diagAt(e, "no matching overload for static method %s::%s with argument types (%s)", td.Name, name, joinTypes(argTypes))
		c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
		return types.Unknown
	}
	c.checkMemberAccess(e, fi.Receiver, fi.Access, name, "method")
	c.checkArgsWithTypes(e, fi, argTypes)
	res := fi.Result
	if res == nil {
		res = types.Void
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallStatic, Method: fi, Func: fi, TypeDef: td, RecvType: recvT, Args: argTypes, Type: res}
	return res
}

func (c *Checker) checkModuleCall(e *ast.CallExpr, me *ast.MemberExpr, md *ModuleInfo) *types.Type {
	sym, ok := md.Exports[me.Name]
	if !ok {
		c.diagAt(me, "module %q has no exported member %q", md.Name, me.Name)
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		return types.Unknown
	}
	switch sym.Kind {
	case SymFunc:
		fs := sym.Funcs
		if len(fs) == 0 && sym.Func != nil {
			fs = []*FuncInfo{sym.Func}
		}
		return c.checkFuncCall(e, fs, me.Name)
	case SymType:
		if sym.TypeDef != nil {
			return c.checkCtorCall(e, sym.TypeDef)
		}
		if sym.Type != nil {
			return c.checkBuiltinOrConvert(e, sym.Type, nil)
		}
	case SymVar:
		ft := sym.Var.Type
		return c.checkCallValue(e, ft)
	}
	for _, a := range e.Args {
		c.checkExpr(a.Value, false)
	}
	c.diagAt(me, "%q in module %q is not callable", me.Name, md.Name)
	return types.Unknown
}

func (c *Checker) checkCtorCall(e *ast.CallExpr, td *TypeDef) *types.Type {
	// Resolve type args if generic.
	var inst *types.Type
	typeArgs := c.resolveTypeArgs(e.TypeArgs)
	if len(td.TypeParams) > 0 && len(typeArgs) == 0 {
		// Try infer from identifier TypeArgs if callee was Ident.
		if id, ok := e.Fun.(*ast.Ident); ok && len(id.TypeArgs) > 0 {
			typeArgs = c.resolveTypeArgs(id.TypeArgs)
		}
	}
	if len(td.TypeParams) > 0 {
		if len(typeArgs) == len(td.TypeParams) {
			inst = c.instantiateTypeDef(td, typeArgs)
			var tps []ast.TypeParam
			for _, tp := range td.TypeParams {
				tp.Constraints = append(tp.Constraints, td.Where[tp.Name]...)
				tps = append(tps, tp)
			}
			c.checkTypeConstraints(tps, typeArgs, e)
		} else {
			// Infer from ctor arguments.
			inferred := make([]*types.Type, len(td.TypeParams))
			if len(td.Ctors) > 0 {
				for i, p := range td.Ctors[0].Params {
					if i < len(e.Args) {
						at := c.checkExpr(e.Args[i].Value, false)
						for ti, tp := range td.TypeParams {
							if p.Type != nil && p.Type.Kind == types.KindUnknown && p.Type.Name == "#"+tp.Name {
								inferred[ti] = at
							}
						}
					}
				}
			}
			if len(typeArgs) > 0 && len(inferred) == len(td.TypeParams) {
				// prefer explicit
			}
			inst = c.instantiateTypeDef(td, inferred)
		}
	} else {
		inst = td.Sem
	}
	// Error/IoError: runtime-provided constructors if class body absent?
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		argTypes = append(argTypes, c.checkExpr(a.Value, false))
	}
	// If no explicit constructors declared, synthesize implicit ctor.
	var ctor *FuncInfo
	if len(td.Ctors) > 0 {
		ms := c.substituteMethods(td.Ctors, inst)
		var ambiguous bool
		ctor, ambiguous = c.pickOverload(ms, argTypes, e)
		if ctor == nil {
			if ambiguous {
				c.diagAt(e, "ambiguous constructor call for %s", td.Name)
			} else {
				c.diagAt(e, "no matching constructor for %s with argument types (%s)", td.Name, joinTypes(argTypes))
			}
			c.Info.Calls[e] = &CallInfo{Kind: CallCtor, TypeDef: td, Type: inst, Args: argTypes}
			return inst
		}
		c.checkMemberAccess(e, ctor.Receiver, ctor.Access, td.Name, "constructor")
		c.checkArgsWithTypes(e, ctor, argTypes)
	} else if td.Kind == "class" || td.Kind == "struct" {
		if len(td.TypeParams) == 0 && td.Kind == "class" && len(argTypes) > 0 {
			c.diagAt(e, "class %s has no constructor accepting %d arguments", td.Name, len(argTypes))
		} else {
			// Implicit default ctor: zero args or aggregate struct initializer.
			if td.Kind == "class" && len(argTypes) == 0 {
				// ok
			} else if td.Kind == "struct" && len(argTypes) != len(td.AllFields) && len(argTypes) > 0 {
				c.diagAt(e, "struct %s expects %d fields in initializer, got %d", td.Name, len(td.AllFields), len(argTypes))
			}
			for i, a := range e.Args {
				if i < len(td.AllFields) {
					c.assignCheck(a.Value, td.AllFields[i].Type, "field "+td.AllFields[i].Name)
				}
			}
		}
	}
	// Implicit copy/structural constructor for structs is ok.
	var instArgs []*types.Type
	if inst != nil {
		instArgs = inst.Args
	}
	ci := &CallInfo{Kind: CallCtor, TypeDef: td, Func: ctor, Method: ctor, Args: argTypes, Type: inst, IsCtor: true, TypeArgs: instArgs}
	c.Info.Calls[e] = ci
	c.Info.Types[e] = inst
	return inst
}

func (c *Checker) checkCallValue(e *ast.CallExpr, ft *types.Type) *types.Type {
	if ft == nil || ft.Kind == types.KindUnknown {
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallFuncValue, Type: types.Unknown}
		c.Info.Types[e] = types.Unknown
		return types.Unknown
	}
	if ft.Kind == types.KindPointer && ft.Elem != nil && ft.Elem.Kind == types.KindFunc {
		ft = ft.Elem
	}
	if ft.Kind != types.KindFunc {
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.diagAt(e, "expression of type %s is not callable", ft.String())
		c.Info.Calls[e] = &CallInfo{Kind: CallUnknown, Type: types.Unknown}
		return types.Unknown
	}
	if len(e.Args) != len(ft.ParamTypes) {
		c.diagAt(e, "expected %d arguments, got %d", len(ft.ParamTypes), len(e.Args))
	}
	argTypes := make([]*types.Type, 0, len(e.Args))
	for i, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		argTypes = append(argTypes, at)
		if i < len(ft.ParamTypes) {
			c.assignCheck(a.Value, ft.ParamTypes[i], "argument "+strconv.Itoa(i+1))
		}
	}
	res := ft.Result
	if res == nil {
		res = types.Void
	}
	c.Info.Calls[e] = &CallInfo{Kind: CallFuncValue, Args: argTypes, Type: res, FuncType: ft}
	c.Info.Types[e] = res
	return res
}

// ---------------------------------------------------------------------------
// `is<T>()` and `as<T>()` on unknown
// ---------------------------------------------------------------------------

func (c *Checker) checkIsAs(e *ast.CallExpr, me *ast.MemberExpr, recvT *types.Type) *types.Type {
	var targ *types.Type
	if len(me.TypeArgs) == 1 {
		targ = c.resolveTypeRefIn(c.mod, me.TypeArgs[0])
	}
	if targ == nil {
		c.diagAt(me, "%s<T>() requires exactly one type argument", me.Name)
		targ = types.Unknown
	}
	if len(e.Args) != 0 {
		c.diagAt(e, "%s<T>() takes no arguments", me.Name)
	}
	if recvT != nil && recvT.Kind != types.KindUnknown && recvT.Kind != types.KindOptional && me.Name == "is" {
		// Calling is<T>() on a known concrete type is permitted (constant-foldable).
	}
	if me.Name == "is" {
		c.Info.IsChecks[e] = targ
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "is", Target: targ, RecvType: recvT, RecvExpr: me.X, Type: types.Bool}
		c.Info.Types[e] = types.Bool
		return types.Bool
	}
	res := types.Optional(targ)
	c.Info.AsChecks[e] = targ
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "as", Target: targ, RecvType: recvT, RecvExpr: me.X, Type: res}
	c.Info.Types[e] = res
	return res
}

// ---------------------------------------------------------------------------
// Member access
// ---------------------------------------------------------------------------

func (c *Checker) checkMember(e *ast.MemberExpr) *types.Type {
	// 1. Module-qualified access: `mod.symbol` or `mod::symbol`.
	if id, ok := e.X.(*ast.Ident); ok && c.mod != nil {
		// Local variable takes precedence over module alias.
		if v := c.lookupLocal(id.Name); v == nil {
			if md, ok := c.mod.Aliases[id.Name]; ok {
				return c.checkModuleMember(e, md)
			}
		}
	}
	// 2. Qualified type/enum access: `Color.Red`, `Type::staticField`, `Tenant::CONST`.
	if td := c.resolveCalleeTypeDef(e.X); td != nil {
		if sym := c.typeMember(e, td, e.Name); sym != nil {
			c.Info.Members[e] = sym
			c.Info.Syms[e] = sym
			return c.symType(sym)
		}
		if td.Kind == "enum" {
			c.diagAt(e, "enum %q has no member %q", td.Name, e.Name)
			return types.Unknown
		}
	}
	// 3. Instance member access.
	recvT := c.checkExpr(e.X, false)
	if recvT == nil {
		recvT = types.Unknown
	}
	optionalChain := e.Optional
	if recvT.Kind == types.KindPointer {
		recvT = recvT.Elem
	}
	// Optional<T> access through `.` or `?.`?
	if recvT.Kind == types.KindOptional {
		if e.Optional || true {
			// Access member of the contained type for regular `.`; result wraps in optional
			// when the access uses `?.`.
			elem := recvT.Elem
			if elem == nil {
				elem = types.Unknown
			}
			inner := c.memberTypeOf(e, elem, false)
			if inner == nil {
				inner = types.Unknown
			}
			if e.Optional {
				res := wrapOptionalResult(inner)
				c.Info.Types[e] = res
				c.Info.OptionalChains[e] = true
				return res
			}
			c.Info.Types[e] = inner
			return inner
		}
	}
	if e.Optional {
		optionalChain = true
	}
	if recvT.Kind == types.KindUnknown {
		if e.Name == "name" || e.Name == "type" {
			// Reflection-like access on unknown is allowed with unknown result.
		}
		res := types.Unknown
		if optionalChain {
			c.Info.OptionalChains[e] = true
		}
		c.Info.Types[e] = res
		return res
	}
	// Enum type value? `Color.name()` handled in member call; `Color.Red` handled above.
	t := c.memberTypeOf(e, recvT, optionalChain)
	if t == nil {
		c.diagAt(e, "type %s has no member %q", recvT.String(), e.Name)
		t = types.Unknown
	}
	if optionalChain {
		t = wrapOptionalResult(t)
		c.Info.OptionalChains[e] = true
	}
	c.Info.Types[e] = t
	return t
}

func wrapOptionalResult(t *types.Type) *types.Type {
	if t == nil {
		return types.Optional(types.Unknown)
	}
	if t.Kind == types.KindOptional {
		return t
	}
	if t.Kind == types.KindVoid || t.Kind == types.KindNil {
		return t
	}
	if t.IsReference() {
		return t
	}
	return types.Optional(t)
}

func (c *Checker) memberTypeOf(e *ast.MemberExpr, recvT *types.Type, chain bool) *types.Type {
	// Builtin container/string properties.
	switch recvT.Kind {
	case types.KindString:
		switch e.Name {
		case "length":
			return types.FuncType(nil, types.I32)
		case "is_empty":
			return types.FuncType(nil, types.Bool)
		}
	case types.KindVector, types.KindArray, types.KindSet, types.KindMap:
		switch e.Name {
		case "length", "size":
			return types.FuncType(nil, types.I32)
		}
	case types.KindEnum:
		if td := c.typeDefOf(recvT); td != nil {
			if sym := c.typeMember(e, td, e.Name); sym != nil {
				c.Info.Members[e] = sym
				c.Info.Syms[e] = sym
				return c.symType(sym)
			}
		}
	}
	if td := c.typeDefOf(recvT); td != nil {
		if fi := findField(td, e.Name); fi != nil {
			c.checkMemberAccess(e, fi.Owner, fi.Access, e.Name, "field")
			ft := fi.Type
			if len(recvT.Args) > 0 && len(td.TypeParams) > 0 {
				subst := map[string]*types.Type{}
				for i, tp := range td.TypeParams {
					if i < len(recvT.Args) {
						subst[tp.Name] = recvT.Args[i]
					}
				}
				ft = substituteTypeVars(ft, subst)
			}
			sym := &Sym{Kind: SymField, Name: e.Name, Field: fi, Type: ft}
			c.Info.Members[e] = sym
			c.Info.Syms[e] = sym
			c.Info.Types[e] = ft
			return ft
		}
		if sf := findStaticField(td, e.Name); sf != nil {
			c.checkMemberAccess(e, sf.Owner, sf.Access, e.Name, "static field")
			sym := &Sym{Kind: SymVar, Name: e.Name, Var: sf, Type: sf.Type, Static: true}
			c.Info.Members[e] = sym
			c.Info.Syms[e] = sym
			c.Info.Types[e] = sf.Type
			return sf.Type
		}
		if ms := c.findMethodInHierarchy(td, e.Name, c.resolveTypeArgs(e.TypeArgs)); len(ms) > 0 {
			ms = c.substituteMethods(ms, recvT)
			fi := ms[0]
			c.checkMemberAccess(e, fi.Receiver, fi.Access, e.Name, "method")
			sym := &Sym{Kind: SymMethod, Name: e.Name, Method: fi, Methods: ms, Type: types.FuncType(methodTypes(fi), fi.Result)}
			c.Info.Members[e] = sym
			c.Info.Syms[e] = sym
			return sym.Type
		}
	}
	// Methods/properties on interfaces (from their OwnMethods already in map).
	return nil
}

func (c *Checker) checkModuleMember(e *ast.MemberExpr, md *ModuleInfo) *types.Type {
	sym, ok := md.Exports[e.Name]
	if !ok {
		c.diagAt(e, "module %q has no exported member %q", md.Name, e.Name)
		return types.Unknown
	}
	c.Info.Members[e] = sym
	c.Info.Syms[e] = sym
	t := c.symType(sym)
	c.Info.Types[e] = t
	return t
}

func (c *Checker) typeMember(node ast.Node, td *TypeDef, name string) *Sym {
	if td == nil {
		return nil
	}
	if td.Kind == "enum" {
		if em := findEnumMember(td, name); em != nil {
			return &Sym{Kind: SymEnumMember, Name: name, EnumMem: em, TypeDef: td, Type: td.Sem}
		}
	}
	if sf := findStaticField(td, name); sf != nil {
		c.checkMemberAccess(node, sf.Owner, sf.Access, name, "static field")
		return &Sym{Kind: SymVar, Name: name, Var: sf, Type: sf.Type, Static: true}
	}
	if td.Kind == "enum" && name == "values" {
		return &Sym{Kind: SymType, Name: name, TypeDef: td, Type: td.Sem}
	}
	if ms := c.findMethodInHierarchy(td, name, nil); len(ms) > 0 {
		fi := ms[0]
		c.checkMemberAccess(node, fi.Receiver, fi.Access, name, "method")
		return &Sym{Kind: SymMethod, Name: name, Method: fi, Methods: ms, Type: types.FuncType(methodTypes(fi), fi.Result), Static: true}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Indexing
// ---------------------------------------------------------------------------

func (c *Checker) checkIndex(e *ast.IndexExpr) *types.Type {
	xt := c.checkExpr(e.X, false)
	if xt == nil {
		xt = types.Unknown
	}
	if xt.Kind == types.KindPointer && xt.Elem != nil {
		xt = xt.Elem
	}
	idxT := c.checkExpr(e.Index, false)
	switch xt.Kind {
	case types.KindString:
		if idxT != nil && !idxT.IsInteger() && idxT.Kind != types.KindUnknown {
			c.diagAt(e.Index, "string index must be an integer, got %s", idxT.String())
		}
		return types.Char
	case types.KindVector, types.KindArray:
		if idxT != nil && !idxT.IsInteger() && idxT.Kind != types.KindUnknown {
			c.diagAt(e.Index, "index must be an integer, got %s", idxT.String())
		}
		if xt.Kind == types.KindArray && idxT != nil && idxT.Kind != types.KindUnknown {
			if v, ok := c.constInt(e.Index); ok && (v < 0 || int(v) >= xt.ArrayLen) {
				c.diagAt(e.Index, "array index %d out of range for array of length %d", v, xt.ArrayLen)
			}
		}
		return xt.Elem
	case types.KindMap:
		if xt.Key != nil && idxT != nil {
			c.assignCheck(e.Index, xt.Key, "map key")
		}
		return xt.Val
	case types.KindUnknown:
		return types.Unknown
	default:
		c.diagAt(e, "cannot index value of type %s", xt.String())
		return types.Unknown
	}
}

// ---------------------------------------------------------------------------
// Lambdas
// ---------------------------------------------------------------------------

func (c *Checker) checkLambda(e *ast.LambdaExpr) *types.Type {
	li := &LambdaInfo{Async: e.Async}
	var paramTypes []*types.Type
	savedTypeParams := c.typeParams
	savedBlock := c.curBlock
	savedThis := c.thisVar
	savedAsync := c.asyncOK
	savedFunc := c.curFunc
	savedDefer := c.deferCount
	savedLoop := c.loop
	c.lambdaStack++
	// Build lambda function scope for captures.
	c.pushBlock(true)
	// Resolve captures.
	for _, cap := range e.Captures {
		switch {
		case cap.This:
			if c.curType == nil {
				c.diagAt(e, "[this] capture outside a class")
				continue
			}
			c.declareLocal("this", c.curType.Sem, nil, false)
			li.Captures = append(li.Captures, CaptureInfo{Name: "this", This: true, Type: c.curType.Sem})
		case cap.AllRef, cap.AllValue:
			// Capture every visible local from enclosing scopes (walk out of lambda block).
			for b := savedBlock; b != nil; b = b.Parent {
				for name, v := range b.Vars {
					if c.lookupLocal(name) == nil {
						c.declareLocal(name, v.Type, nil, v.Const)
					}
					li.Captures = append(li.Captures, CaptureInfo{Name: name, Var: v, ByRef: cap.AllRef, Type: v.Type})
				}
				if b.IsFunc {
					break
				}
			}
		case cap.Name != "":
			v := c.lookupLocal(cap.Name)
			if v == nil && c.curType != nil {
				if fi := findField(c.curType, cap.Name); fi != nil {
					li.Captures = append(li.Captures, CaptureInfo{Name: cap.Name, Type: fi.Type})
					continue
				}
			}
			if v == nil && c.mod != nil {
				if g, ok := c.mod.Globals[cap.Name]; ok {
					li.Captures = append(li.Captures, CaptureInfo{Name: cap.Name, Var: g, Type: g.Type})
					continue
				}
			}
			if v == nil {
				c.diagAt(e, "cannot capture unknown variable %q", cap.Name)
				continue
			}
			// Bring captured variable into lambda scope.
			c.declareLocal(cap.Name, v.Type, nil, v.Const)
			li.Captures = append(li.Captures, CaptureInfo{Name: cap.Name, Var: v, ByRef: cap.ByRef, Type: v.Type})
		}
	}
	// If capture-all wasn't used and no explicit captures, still allow enclosing?
	// Spec: [] captures nothing; other captures only. So do not copy scope implicitly.
	// Parameters.
	for _, p := range e.Params {
		var pt *types.Type
		if p.Type != nil {
			pt = c.resolveTypeRefIn(c.mod, p.Type)
		} else {
			pt = types.Unknown
		}
		pi := ParamInfo{Name: p.Name, Variadic: p.Variadic}
		if p.Variadic {
			pi.ElemType = pt
			pi.Type = types.Vector(pt)
		} else {
			pi.Type = pt
		}
		li.Params = append(li.Params, pi)
		c.declareLocal(p.Name, pi.Type, nil, false)
		paramTypes = append(paramTypes, pi.Type)
	}
	var res *types.Type
	if e.ReturnType != nil {
		res = c.resolveTypeRefIn(c.mod, e.ReturnType)
	}
	c.asyncOK = e.Async
	c.deferCount = 0
	c.loop = 0
	if e.Body != nil {
		// Check body in lambda function scope.
		for _, st := range e.Body.Stmts {
			c.checkStmt(st)
		}
	}
	if res == nil {
		res = inferLambdaReturn(e.Body, c)
	}
	c.loop = savedLoop
	c.deferCount = savedDefer
	c.curFunc = savedFunc
	c.asyncOK = savedAsync
	c.thisVar = savedThis
	c.curBlock = savedBlock
	c.typeParams = savedTypeParams
	c.lambdaStack--
	li.Result = res
	ft := types.FuncType(paramTypes, res)
	li.Func = &FuncInfo{Params: li.Params, Result: res, IsAsync: e.Async, Name: "lambda", Mod: c.mod}
	c.Info.Lambdas[e] = li
	c.Info.Types[e] = ft
	return ft
}

// inferLambdaReturn finds the first `return expr` type in a lambda body.
func inferLambdaReturn(body *ast.BlockStmt, c *Checker) *types.Type {
	var res *types.Type
	if body == nil {
		return types.Void
	}
	ast.Walk(body, func(n ast.Node) bool {
		rs, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		if rs.Value != nil {
			if t := c.Info.Types[rs.Value]; t != nil && t.Kind != types.KindUnknown {
				if res == nil || res.Kind == types.KindUnknown {
					res = t
				}
			} else if sl, ok := rs.Value.(*ast.StringLit); ok {
				_ = sl
				res = types.String
			}
		}
		return false
	})
	if res == nil {
		// If no return with a value, void unless the body is a single expression? Lambdas require block.
		if hasBareReturn(body) {
			res = types.Void
		} else {
			res = types.Void
		}
	}
	return res
}

func hasBareReturn(body *ast.BlockStmt) bool {
	found := false
	ast.Walk(body, func(n ast.Node) bool {
		if rs, ok := n.(*ast.ReturnStmt); ok && rs.Value == nil && len(rs.Multi) == 0 {
			found = true
		}
		return true
	})
	return found
}

// ---------------------------------------------------------------------------
// nameof / reflect
// ---------------------------------------------------------------------------

func (c *Checker) checkNameOf(e *ast.NameOfExpr) *types.Type {
	name := ""
	switch x := e.X.(type) {
	case *ast.Ident:
		name = x.Name
	case *ast.MemberExpr:
		name = x.Name
	case *ast.TypeExprNode:
		if x.Type != nil {
			if x.Type.Name != "" {
				name = x.Type.Name
			}
		} else {
			name = "?"
		}
	default:
		c.diagAt(e, "nameof expects an identifier or type")
	}
	c.Info.NameOf[e] = name
	c.Info.Types[e] = types.String
	return types.String
}

func (c *Checker) checkReflect(e *ast.ReflectExpr) *types.Type {
	if e.IsType && e.Type != nil {
		c.Info.ReflectTypes[e] = c.resolveTypeRefIn(c.mod, e.Type)
	} else if e.X != nil {
		c.Info.ReflectTypes[e] = c.checkExpr(e.X, false)
	}
	// Reflection value type: the runtime type object is represented as `unknown`.
	return types.Unknown
}

// ---------------------------------------------------------------------------
// Builtins: conversions and builtin methods
// ---------------------------------------------------------------------------

func (c *Checker) checkFeatureCall(e *ast.CallExpr) *types.Type {
	if len(e.Args) != 1 {
		c.diagAt(e, "feature() expects exactly one string literal argument")
		for _, a := range e.Args {
			c.checkExpr(a.Value, false)
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "feature", Type: types.Bool}
		return types.Bool
	}
	arg := e.Args[0].Value
	lit, ok := arg.(*ast.StringLit)
	if !ok {
		c.checkExpr(arg, false)
		c.diagAt(arg, "feature() argument must be a string literal")
		c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "feature", Type: types.Bool}
		return types.Bool
	}
	c.Info.Types[lit] = types.String
	c.Info.Calls[e] = &CallInfo{Kind: CallBuiltin, Builtin: "feature", Type: types.Bool}
	return types.Bool
}

func (c *Checker) checkBuiltinOrConvert(e *ast.CallExpr, target *types.Type, typeArgs []*ast.TypeRef) *types.Type {
	var args []*types.Type
	for _, a := range e.Args {
		args = append(args, c.checkExpr(a.Value, false))
	}
	if target == nil {
		c.diagAt(e, "unknown conversion target")
		return types.Unknown
	}
	if target.Kind == types.KindUnknown {
		// `unknown(x)` boxes any value; type-parameter placeholders (`#T`) convert similarly.
		c.Info.Calls[e] = &CallInfo{Kind: CallConvert, Target: target, Type: target, IsConversion: true, Args: args}
		c.Info.Types[e] = target
		c.Info.CastTargets[e] = target
		return target
	}
	// Generic constructors like vector<i32>(...) unlikely; handle builtin collections in braced path.
	switch target.Kind {
	case types.KindVector, types.KindMap, types.KindSet, types.KindArray, types.KindOptional:
		res := target
		if target.Kind == types.KindVector && target.Elem != nil && target.Elem.Kind == types.KindUnknown && len(args) > 0 {
			// vector(x) copy from another vector
			if args[0].Kind == types.KindVector {
				res = args[0]
			}
		}
		c.Info.Calls[e] = &CallInfo{Kind: CallConvert, Target: target, Type: res, IsConversion: true, Args: args}
		c.Info.Types[e] = res
		c.Info.CastTargets[e] = res
		return res
	}
	// Enforce conversion rules loosely for numeric/string/unknown.
	if target.Kind == types.KindString {
		// string(x) for any type is allowed (formatting/conversion).
	} else if target.IsNumeric() {
		if len(args) != 1 {
			c.diagAt(e, "conversion to %s expects 1 argument, got %d", target.String(), len(args))
		} else if args[0].Kind != types.KindUnknown && !args[0].IsNumeric() && args[0].Kind != types.KindString && args[0].Kind != types.KindEnum && args[0].Kind != types.KindChar && args[0].Kind != types.KindBool {
			c.diagAt(e, "cannot convert %s to %s", args[0].String(), target.String())
		}
	} else if target.Kind == types.KindBool {
		if len(args) != 1 {
			c.diagAt(e, "conversion to bool expects 1 argument")
		} else if args[0].Kind != types.KindUnknown && args[0].Kind != types.KindBool {
			c.diagAt(e, "cannot convert %s to bool", args[0].String())
		}
	} else if target.Kind == types.KindDecimal {
		if len(args) != 1 {
			c.diagAt(e, "decimal(...) expects 1 argument")
		}
	} else if target.Kind == types.KindChar {
		if len(args) != 1 {
			c.diagAt(e, "char(...) expects 1 argument")
		}
	}
	ci := &CallInfo{Kind: CallConvert, Target: target, Type: target, IsConversion: true, Args: args}
	c.Info.Calls[e] = ci
	c.Info.Types[e] = target
	c.Info.CastTargets[e] = target
	return target
}

// builtinMethod returns synthesized method signatures for built-in types.
func (c *Checker) builtinMethod(recvT *types.Type, name string, typeArgs []*ast.TypeRef) []*FuncInfo {
	if recvT == nil {
		return nil
	}
	mk := func(res *types.Type, params ...ParamInfo) []*FuncInfo {
		return []*FuncInfo{{Name: name, Params: params, Result: res, Builtin: "builtin"}}
	}
	if recvT.Kind == types.KindEnum {
		switch name {
		case "name":
			return mk(types.String)
		}
	}
	if recvT.Kind == types.KindUnknown {
		switch name {
		case "name", "kind", "tag":
			if name == "tag" {
				return mk(types.String, ParamInfo{Name: "key", Type: types.String})
			}
			return mk(types.String)
		case "is_struct", "is_class", "is_enum", "has_decorator":
			if name == "has_decorator" {
				return mk(types.Bool, ParamInfo{Name: "name", Type: types.String})
			}
			return mk(types.Bool)
		case "field_count", "method_count":
			return mk(types.I32)
		case "fields", "methods", "members":
			return mk(types.Vector(types.Unknown))
		case "field", "method":
			return mk(types.Unknown, ParamInfo{Name: "name", Type: types.String})
		case "create":
			return mk(types.Unknown)
		case "type":
			return mk(types.Unknown)
		case "get", "value":
			return mk(types.Unknown)
		case "set":
			return mk(types.Void, ParamInfo{Name: "v", Type: types.Unknown})
		case "call":
			return mk(types.Unknown, ParamInfo{Name: "name", Type: types.String})
		case "get_decorator":
			return mk(types.Unknown, ParamInfo{Name: "name", Type: types.String})
		case "to_string":
			return mk(types.String)
		}
	}
	// enum type name() isn't method call on instance; handled on instance.
	switch recvT.Kind {
	case types.KindString:
		switch name {
		case "length", "byte_length", "index_of":
			if name == "index_of" {
				return mk(types.I32, ParamInfo{Name: "sub", Type: types.String})
			}
			return mk(types.I32)
		case "substring":
			return mk(types.String, ParamInfo{Name: "start", Type: types.I32}, ParamInfo{Name: "length", Type: types.I32})
		case "contains", "starts_with", "ends_with":
			return mk(types.Bool, ParamInfo{Name: "s", Type: types.String})
		case "split":
			return mk(types.Vector(types.String), ParamInfo{Name: "sep", Type: types.String})
		case "trim", "to_lower", "to_upper":
			return mk(types.String)
		case "replace":
			return mk(types.String, ParamInfo{Name: "old", Type: types.String}, ParamInfo{Name: "new", Type: types.String})
		case "is_empty":
			return mk(types.Bool)
		case "to_string":
			return mk(types.String)
		case "clone":
			return mk(types.String)
		case "char_at":
			return mk(types.Char, ParamInfo{Name: "i", Type: types.I32})
		}
	case types.KindVector:
		el := recvT.Elem
		if el == nil {
			el = types.Unknown
		}
		switch name {
		case "push":
			return mk(types.Void, ParamInfo{Name: "v", Type: el})
		case "pop":
			return mk(el)
		case "size", "length":
			return mk(types.I32)
		case "is_empty":
			return mk(types.Bool)
		case "resize":
			return mk(types.Void, ParamInfo{Name: "n", Type: types.I32})
		case "clear":
			return mk(types.Void)
		case "contains":
			return mk(types.Bool, ParamInfo{Name: "v", Type: el})
		case "clone":
			return mk(recvT)
		case "get":
			return mk(el, ParamInfo{Name: "i", Type: types.I32})
		case "set":
			return mk(types.Void, ParamInfo{Name: "i", Type: types.I32}, ParamInfo{Name: "v", Type: el})
		case "map":
			var u *types.Type = types.Unknown
			var fnT *types.Type = types.FuncType([]*types.Type{el}, types.Unknown)
			if len(typeArgs) == 1 {
				u = c.resolveTypeRefIn(c.mod, typeArgs[0])
				fnT = types.FuncType([]*types.Type{el}, u)
			}
			fi := &FuncInfo{Name: "map", Result: types.Vector(u), Builtin: "vector.map"}
			_ = fnT
			return []*FuncInfo{fi}
		case "filter":
			return mk(recvT, ParamInfo{Name: "fn", Type: types.FuncType([]*types.Type{el}, types.Bool)})
		case "for_each":
			return mk(types.Void, ParamInfo{Name: "fn", Type: types.FuncType([]*types.Type{el}, types.Void)})
		}
	case types.KindArray:
		el := recvT.Elem
		if el == nil {
			el = types.Unknown
		}
		switch name {
		case "length", "size":
			return mk(types.I32)
		case "get":
			return mk(el, ParamInfo{Name: "i", Type: types.I32})
		case "clone":
			return mk(recvT)
		}
	case types.KindMap:
		kt, vt := recvT.Key, recvT.Val
		if kt == nil {
			kt = types.Unknown
		}
		if vt == nil {
			vt = types.Unknown
		}
		switch name {
		case "get":
			return mk(types.Optional(vt), ParamInfo{Name: "k", Type: kt})
		case "insert", "set":
			return mk(types.Void, ParamInfo{Name: "k", Type: kt}, ParamInfo{Name: "v", Type: vt})
		case "contains", "has":
			return mk(types.Bool, ParamInfo{Name: "k", Type: kt})
		case "remove", "delete":
			return mk(types.Bool, ParamInfo{Name: "k", Type: kt})
		case "size", "length":
			return mk(types.I32)
		case "is_empty":
			return mk(types.Bool)
		case "clear":
			return mk(types.Void)
		case "clone":
			return mk(recvT)
		case "keys":
			return mk(types.Vector(kt))
		case "values":
			return mk(types.Vector(vt))
		}
	case types.KindSet:
		el := recvT.Elem
		if el == nil {
			el = types.Unknown
		}
		switch name {
		case "insert", "add":
			return mk(types.Void, ParamInfo{Name: "v", Type: el})
		case "contains":
			return mk(types.Bool, ParamInfo{Name: "v", Type: el})
		case "remove", "delete":
			return mk(types.Bool, ParamInfo{Name: "v", Type: el})
		case "size", "length":
			return mk(types.I32)
		case "is_empty":
			return mk(types.Bool)
		case "clear":
			return mk(types.Void)
		case "clone":
			return mk(recvT)
		}
	case types.KindOptional:
		el := recvT.Elem
		if el == nil {
			el = types.Unknown
		}
		switch name {
		case "has_value", "is_some":
			return mk(types.Bool)
		case "value", "unwrap":
			return mk(el)
		case "value_or":
			return mk(el, ParamInfo{Name: "default", Type: el})
		case "clone":
			return mk(recvT)
		}
	case types.KindDecimal:
		switch name {
		case "to_string":
			return mk(types.String)
		}
	case types.KindPromise:
		el := recvT.Elem
		if el == nil {
			el = types.Unknown
		}
		switch name {
		case "then":
			return mk(types.Promise(el), ParamInfo{Name: "fn", Type: types.Unknown})
		case "catch":
			return mk(types.Promise(el), ParamInfo{Name: "fn", Type: types.Unknown})
		}
	}
	return nil
}

func (c *Checker) optionalMethod(name string) []*FuncInfo {
	switch name {
	case "has_value", "is_some":
		return []*FuncInfo{{Name: name, Result: types.Bool}}
	case "value", "unwrap":
		return []*FuncInfo{{Name: name, Result: types.Unknown}}
	}
	return nil
}

func (c *Checker) checkBuiltinMethodCall(e *ast.CallExpr, me *ast.MemberExpr, recvT *types.Type, ms []*FuncInfo) *types.Type {
	fi := ms[0]
	argTypes := make([]*types.Type, 0, len(e.Args))
	for _, a := range e.Args {
		at := c.checkExpr(a.Value, false)
		if a.Spread && at != nil && (at.Kind == types.KindVector || at.Kind == types.KindArray) {
			at = at.Elem
		}
		argTypes = append(argTypes, at)
	}
	// Validate fixed parameter types (best-effort for builtins).
	if fi.Name != "map" && fi.Name != "filter" && fi.Name != "for_each" && fi.Name != "call" {
		if len(e.Args) != len(fi.Params) && !(fi.Name == "substring" && len(e.Args) == 1) {
			c.diagAt(e, "method %s expects %d arguments, got %d", me.Name, len(fi.Params), len(e.Args))
		}
		for i, a := range e.Args {
			if i < len(fi.Params) && fi.Params[i].Type != nil && fi.Params[i].Type.Kind != types.KindUnknown {
				c.assignCheck(a.Value, fi.Params[i].Type, "argument "+strconv.Itoa(i+1))
			}
		}
	}
	res := fi.Result
	if res == nil {
		res = types.Void
	}
	// Vector.map<U>: infer U from lambda result when not explicit.
	if me.Name == "map" && recvT.Kind == types.KindVector {
		if len(e.Args) == 1 {
			if lam, ok := e.Args[0].Value.(*ast.LambdaExpr); ok {
				if li := c.Info.Lambdas[lam]; li != nil && li.Result != nil {
					res = types.Vector(li.Result)
				}
			}
		}
	}
	bi := &CallInfo{Kind: CallBuiltin, Method: fi, Builtin: "method:" + me.Name, RecvType: recvT, RecvExpr: me.X, Args: argTypes, TypeArgs: c.resolveTypeArgs(me.TypeArgs), Type: res}
	c.Info.Calls[e] = bi
	c.Info.Types[e] = res
	return res
}

// ---------------------------------------------------------------------------
// Helper functions
// ---------------------------------------------------------------------------

func (c *Checker) pickCtor(td *TypeDef, argTypes []*types.Type) *FuncInfo {
	if len(td.Ctors) == 0 {
		return nil
	}
	if len(argTypes) == 0 {
		for _, ct := range td.Ctors {
			if len(ct.Params) == 0 {
				return ct
			}
		}
		return td.Ctors[0]
	}
	for _, ct := range td.Ctors {
		if len(ct.Params) != len(argTypes) {
			continue
		}
		ok := true
		for i, p := range ct.Params {
			if argTypes[i] == nil || argTypes[i].Kind == types.KindUnknown {
				continue
			}
			if !types.Equal(argTypes[i], p.Type) && !c.compatible(argTypes[i], p.Type) {
				ok = false
				break
			}
		}
		if ok {
			return ct
		}
	}
	return nil
}

func (c *Checker) checkMemberRef(e *ast.MemberRefExpr) *types.Type {
	xt := c.checkExpr(e.X, false)
	rt := c.checkExpr(e.Ref, false)
	// `(obj.*ref)(args)` is the invocation form of a member function pointer.
	// The parser wraps this MemberRefExpr as the callee of a CallExpr; in both
	// cases the callable signature is the referenced function type.
	if rt != nil && rt.Kind == types.KindPointer && rt.Elem != nil && rt.Elem.Kind == types.KindFunc {
		c.Info.Types[e] = rt.Elem
		return rt.Elem
	}
	if rt != nil && rt.Kind == types.KindFunc {
		c.Info.Types[e] = rt
		return rt
	}
	t := types.Unknown
	if xt != nil && xt.Kind != types.KindUnknown && rt != nil && rt.Kind != types.KindUnknown {
		// Member function references may be stored as boxed unknown/pointer
		// depending on inference; keep the callable shape if available.
	}
	if rt != nil && rt.Kind == types.KindUnknown {
		t = types.Unknown
	}
	c.Info.Types[e] = t
	return t
}

var _ = xm.Trim
