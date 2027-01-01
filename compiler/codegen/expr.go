package codegen

import (
	"math"
	"strconv"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// ---------------------------------------------------------------------------
// Expression lowering
// ---------------------------------------------------------------------------

// expr lowers an expression and returns (SSA value, static type).
// Reference-typed results own a +1 reference; callers must release them
// when the value is no longer needed (use dropTmp/dropRef).
func (g *gen) expr(e ast.Expr) (string, *types.Type) {
	v, t := g.exprRaw(e)
	return v, g.subst(t)
}

func (g *gen) exprRaw(e ast.Expr) (string, *types.Type) {
	if e == nil {
		return zeroLL("ptr"), types.Void
	}
	c := g.curFn
	switch x := e.(type) {
	case *ast.GroupExpr:
		return g.expr(x.X)
	case *ast.IntLit:
		return g.emitIntLit(x)
	case *ast.FloatLit:
		v, _ := strconv.ParseFloat(strings.ReplaceAll(x.Value, "_", ""), 64)
		return g.floatLit(v), types.F64
	case *ast.BoolLit:
		if x.Value {
			return "true", types.Bool
		}
		return "false", types.Bool
	case *ast.CharLit:
		return xm.I(int64(x.Value)), types.Char
	case *ast.StringLit:
		t := g.typeOf(x)
		if t == nil || t.Kind == types.KindUnknown {
			t = types.String
		}
		return g.stringGlobal(x.Value), t
	case *ast.NilLit:
		return "null", types.Nil
	case *ast.TemplateExpr:
		return g.emitTemplate(x)
	case *ast.Ident:
		return g.emitIdent(x)
	case *ast.UnaryExpr:
		return g.emitUnary(x)
	case *ast.UpdateExpr:
		return g.emitUpdate(x)
	case *ast.BinaryExpr:
		return g.emitBinary(x)
	case *ast.AssignExpr:
		return g.emitAssign(x)
	case *ast.TernaryExpr:
		return g.emitTernary(x)
	case *ast.CallExpr:
		return g.emitCall(x)
	case *ast.MemberExpr:
		return g.emitMember(x)
	case *ast.MemberRefExpr:
		return g.emitMemberRef(x)
	case *ast.IndexExpr:
		return g.emitIndex(x)
	case *ast.InitListExpr:
		return g.emitInitList(x, nil)
	case *ast.RangeExpr:
		// A range value has no standalone runtime form; return start as i64.
		sv, _ := g.expr(x.Start)
		return g.toI64(sv, g.typeOf(x.Start)), types.I64
	case *ast.SpreadExpr:
		return g.expr(x.X)
	case *ast.AwaitExpr:
		v, vt := g.expr(x.X)
		if vt != nil && vt.Kind == types.KindPromise {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_promise_await(ptr ", v, ")"))
			c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
			resT := g.typeOf(x)
			if resT == nil || resT.Kind == types.KindUnknown {
				return r, types.Unknown
			}
			if resT.Kind == types.KindBool {
				un := g.unboxValue(r, resT)
				c.emit(xm.StringCat("  call void @xm_release(ptr ", r, ")"))
				return un, resT
			}
			if isRefType(resT) {
				un := g.unboxValue(r, resT)
				c.emit(xm.StringCat("  call void @xm_release(ptr ", r, ")"))
				return un, resT
			}
			un := g.unboxValue(r, resT)
			c.emit(xm.StringCat("  call void @xm_release(ptr ", r, ")"))
			return un, resT
		}
		return v, vt
	case *ast.LambdaExpr:
		return g.emitLambdaValue(x)
	case *ast.NameOfExpr:
		name := g.info.NameOf[x]
		return g.stringGlobal(name), types.String
	case *ast.ReflectExpr:
		return g.emitReflect(x)
	case *ast.TypeExprNode:
		return "null", types.Unknown
	case *ast.BadExpr:
		return "null", types.Unknown
	}
	return "null", types.Unknown
}

func (g *gen) floatLit(v float64) string {
	// LLVM double literal in hexadecimal form guarantees exact round-trip.
	bits := math.Float64bits(v)
	return xm.StringCat("0x", strings.ToUpper(strconv.FormatUint(bits, 16)))
}

func (g *gen) emitIntLit(x *ast.IntLit) (string, *types.Type) {
	t := g.typeOf(x)
	if t == nil || t.Kind == types.KindUnknown {
		t = types.I32
	}
	s := strings.ReplaceAll(x.Value, "_", "")
	u, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		// Could be large i128 or binary/octal raw.
		base := 10
		switch x.Radix {
		case 16:
			base = 16
		case 8:
			base = 8
		case 2:
			base = 2
		}
		if v2, err2 := strconv.ParseUint(s, base, 64); err2 == nil {
			u = v2
		}
	}
	lt := g.llType(t)
	switch lt {
	case "i1":
		if u != 0 {
			return "true", t
		}
		return "false", t
	case "double":
		return g.floatLit(float64(int64(u))), t
	default:
		return xm.I(int64(u)), t
	}
}

// ---------------------------------------------------------------------------
// Identifiers and variables
// ---------------------------------------------------------------------------

func (g *gen) emitIdent(x *ast.Ident) (string, *types.Type) {
	c := g.curFn
	sym := g.info.Idents[x]
	if sym == nil {
		sym = g.info.Syms[x]
	}
	if sym == nil {
		return "null", g.typeOf(x)
	}
	switch sym.Kind {
	case checker.SymVar:
		if sym.Var != nil {
			if sl := g.lookupVar(sym.Var); sl != nil {
				return g.loadVar(sl), sym.Var.Type
			}
			if sym.Var.Global || sym.Var.Static {
				return g.loadGlobal(sym.Var)
			}
		}
		// Fallback: lookup by name.
		if sl := g.lookupSlot(x.Name); sl != nil {
			return g.loadVar(sl), sl.t
		}
		return "null", g.typeOf(x)
	case checker.SymField:
		// Implicit this.field or static field.
		if sym.Field != nil {
			if sym.Field.Static || sym.Static {
				if v, _ := g.staticFieldAddr(sym.Field); v != "" {
					return g.loadFromAddr(v, sym.Field.Type), sym.Field.Type
				}
			}
			recv := g.thisObj()
			if recv != "" {
				off := g.fieldOffset(sym.Field.Owner, sym.Field)
				fp := c.temp()
				c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", recv, ", i64 ", xm.I(off)))
				ft := g.subst(sym.Field.Type)
				return g.loadFromAddr(fp, ft), ft
			}
		}
		return "null", g.typeOf(x)
	case checker.SymEnumMember:
		if sym.EnumMem != nil {
			t := sym.Type
			if t == nil && sym.EnumMem.Owner != nil {
				t = sym.EnumMem.Owner.Sem
			}
			if t == nil {
				t = types.I32
			}
			lt := g.llType(t)
			if lt == "i1" {
				if sym.EnumMem.Value != 0 {
					return "true", t
				}
				return "false", t
			}
			return xm.I(sym.EnumMem.Value), t
		}
		return "0", types.I32
	case checker.SymFunc:
		// Function reference used as a value -> wrap into closure.
		if sym.Func != nil {
			return g.makeClosure(sym.Func, false, "", nil), types.FuncType(nil, sym.Func.Result)
		}
		if len(sym.Funcs) > 0 && sym.Funcs[0] != nil {
			return g.makeClosure(sym.Funcs[0], false, "", nil), types.FuncType(nil, sym.Funcs[0].Result)
		}
		return "null", types.Unknown
	case checker.SymType:
		return "null", types.Unknown
	case checker.SymSuper:
		return g.thisObj(), sym.Type
	case checker.SymSpecial:
		switch sym.SpecialKind {
		case "__LINE__":
			return xm.I(sym.SpecialInt), types.I32
		case "__FILE__":
			return g.stringGlobal(sym.SpecialText), types.String
		case "__FUNC__":
			return g.stringGlobal(g.funcDisplayName()), types.String
		case "__CLASS__":
			return g.stringGlobal(g.classDisplayName()), types.String
		}
	}
	return "null", g.typeOf(x)
}

func (g *gen) thisObj() string {
	c := g.curFn
	if c.this == "" {
		return ""
	}
	v := c.temp()
	c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", c.this))
	return v
}

func (g *gen) loadVar(sl *slot) string {
	c := g.curFn
	lt := g.llType(sl.t)
	if lt == "void" {
		lt = "ptr"
	}
	v := c.temp()
	c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", sl.ptr))
	if isRefType(sl.t) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
	}
	return v
}

func (g *gen) loadGlobal(v *checker.VarInfo) (string, *types.Type) {
	c := g.curFn
	t := v.Type
	if t == nil {
		t = types.Unknown
	}
	sym := g.globalSym(v)
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr @", sym))
	if isRefType(t) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", r, ")"))
	}
	return r, t
}

func (g *gen) loadFromAddr(addr string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	v := c.temp()
	c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", addr))
	if isRefType(t) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
	}
	return v
}

func (g *gen) storeVar(sl *slot, val string, vt *types.Type) {
	c := g.curFn
	lt := g.llType(sl.t)
	if lt == "void" {
		lt = "ptr"
	}
	if isRefType(sl.t) {
		old := c.temp()
		c.emit(xm.StringCat("  ", old, " = load ptr, ptr ", sl.ptr))
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
		c.emit(xm.StringCat("  store ptr ", val, ", ptr ", sl.ptr))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", old, ")"))
		return
	}
	c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", sl.ptr))
}

func (g *gen) staticFieldAddr(f *checker.FieldInfo) (string, *types.Type) {
	if f == nil {
		return "", nil
	}
	// Find VarInfo in static maps.
	for _, vi := range g.info.StaticVars {
		if vi != nil && vi.Field == f {
			return xm.StringCat("@", g.globalSym(vi)), f.Type
		}
	}
	return "", nil
}

// ---------------------------------------------------------------------------
// Addresses (lvalues)
// ---------------------------------------------------------------------------

// lvalue returns (address, type, owned) where owned indicates the address is
// a temporary heap allocation that must be released after use.
func (g *gen) lvalue(e ast.Expr) (string, *types.Type, bool) {
	c := g.curFn
	switch x := e.(type) {
	case *ast.GroupExpr:
		return g.lvalue(x.X)
	case *ast.Ident:
		sym := g.info.Idents[x]
		if sym == nil {
			sym = g.info.Syms[x]
		}
		if sym != nil {
			switch sym.Kind {
			case checker.SymVar:
				if sym.Var != nil {
					if sl := g.lookupVar(sym.Var); sl != nil {
						return sl.ptr, sl.t, false
					}
					if sym.Var.Global || sym.Var.Static {
						return xm.StringCat("@", g.globalSym(sym.Var)), g.subst(sym.Var.Type), false
					}
				}
			case checker.SymField:
				if sym.Field != nil {
					if sym.Field.Static || sym.Static {
						if a, t := g.staticFieldAddr(sym.Field); a != "" {
							return a, t, false
						}
					}
					recv := g.thisObj()
					if recv != "" {
						off := g.fieldOffset(sym.Field.Owner, sym.Field)
						fp := c.temp()
						c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", recv, ", i64 ", xm.I(off)))
						return fp, g.subst(sym.Field.Type), false
					}
				}
			}
		}
		if sl := g.lookupSlot(x.Name); sl != nil {
			return sl.ptr, sl.t, false
		}
	case *ast.MemberExpr:
		sym := g.info.Members[x]
		if sym != nil {
			if sym.Kind == checker.SymVar && sym.Var != nil && (sym.Var.Global || sym.Var.Static) {
				return xm.StringCat("@", g.globalSym(sym.Var)), sym.Var.Type, false
			}
			if sym.Kind == checker.SymField && sym.Field != nil {
				if sym.Field.Static {
					if a, t := g.staticFieldAddr(sym.Field); a != "" {
						return a, t, false
					}
				}
				obj, ot := g.expr(x.X)
				isPtr := ot != nil && ot.Kind == types.KindPointer
				if ot != nil && ot.Kind == types.KindOptional && ot.Elem != nil {
					data := c.temp()
					c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", obj, ")"))
					inner := c.temp()
					c.emit(xm.StringCat("  ", inner, " = load ptr, ptr ", data))
					g.dropRef(obj)
					obj = inner
					ot = ot.Elem
				}
				td := sym.Field.Owner
				if td == nil {
					td = g.typeDefOfType(ot)
				}
				off := g.fieldOffset(td, sym.Field)
				fp := c.temp()
				c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
				if !isPtr {
					g.dropRef(obj)
				}
				return fp, g.subst(sym.Field.Type), false
			}
		}
		// If object itself came from a pointer deref or field of temporary, not assignable.
	case *ast.IndexExpr:
		xt := g.typeOf(x.X)
		if xt != nil && xt.Kind == types.KindPointer && xt.Elem != nil {
			xt = xt.Elem
		}
		base, bt := g.expr(x.X)
		idx, _ := g.expr(x.Index)
		if bt != nil && bt.Kind == types.KindPointer && bt.Elem != nil {
			bt = bt.Elem
		}
		switch {
		case bt != nil && bt.Kind == types.KindArray:
			idx64 := g.toI64(idx, g.typeOf(x.Index))
			slotPtr := c.temp()
			c.emit(xm.StringCat("  ", slotPtr, " = call ptr @xm_array_get(ptr ", base, ", i64 ", idx64, ")"))
			// Note: array elements live in runtime memory; no owner release here.
			return slotPtr, xt.Elem, false
		case bt != nil && bt.Kind == types.KindVector:
			idx64 := g.toI64(idx, g.typeOf(x.Index))
			slotPtr := c.temp()
			c.emit(xm.StringCat("  ", slotPtr, " = call ptr @xm_vec_get(ptr ", base, ", i64 ", idx64, ")"))
			return slotPtr, xt.Elem, false
		case bt != nil && bt.Kind == types.KindMap:
			key := g.asKeyValue(x.Index, idx, bt.Key)
			slotPtr := c.temp()
			c.emit(xm.StringCat("  ", slotPtr, " = call ptr @xm_map_get_ptr(ptr ", base, ", ptr ", key, ")"))
			// `m[k] = v` must insert a new entry when k is absent; otherwise
			// indexing yields a null slot and the store would segfault.
			resSlot := c.temp()
			c.emit(xm.StringCat("  ", resSlot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", slotPtr, ", ptr ", resSlot))
			isNull := c.temp()
			c.emit(xm.StringCat("  ", isNull, " = icmp eq ptr ", slotPtr, ", null"))
			okL := c.label("map_lv_ok")
			insL := c.label("map_lv_ins")
			c.emit(xm.StringCat("  br i1 ", isNull, ", label %", insL, ", label %", okL))
			c.emit(xm.StringCat(insL, ":"))
			c.terminated = false
			vlt := g.llType(xt.Val)
			if vlt == "void" {
				vlt = "ptr"
			}
			zeroSlot := c.temp()
			c.emit(xm.StringCat("  ", zeroSlot, " = alloca ", vlt))
			c.emit(xm.StringCat("  store ", vlt, " ", zeroLL(vlt), ", ptr ", zeroSlot))
			c.emit(xm.StringCat("  call void @xm_map_insert(ptr ", base, ", ptr ", key, ", ptr ", zeroSlot, ")"))
			newPtr := c.temp()
			c.emit(xm.StringCat("  ", newPtr, " = call ptr @xm_map_get_ptr(ptr ", base, ", ptr ", key, ")"))
			c.emit(xm.StringCat("  store ptr ", newPtr, ", ptr ", resSlot))
			c.emit(xm.StringCat("  br label %", okL))
			c.emit(xm.StringCat(okL, ":"))
			c.terminated = false
			finalPtr := c.temp()
			c.emit(xm.StringCat("  ", finalPtr, " = load ptr, ptr ", resSlot))
			return finalPtr, xt.Val, false
		}
		_ = bt
	case *ast.UnaryExpr:
		if x.Op == "*" {
			ptr, _ := g.expr(x.X)
			return ptr, g.typeOf(x), false
		}
	}
	return "", g.typeOf(e), false
}

// ---------------------------------------------------------------------------
// Unary / update
// ---------------------------------------------------------------------------

func (g *gen) emitUnary(x *ast.UnaryExpr) (string, *types.Type) {
	c := g.curFn
	if fi := g.info.UnaryOps[x]; fi != nil {
		recv, rt := g.expr(x.X)
		args := g.boxAll([]ast.Expr{x.X}, []string{recv}, []*types.Type{rt})
		res, resT := g.callFunc(fi, recv, args, x, false)
		g.dropTmp(recv, rt)
		_ = args
		return res, resT
	}
	switch x.Op {
	case "!":
		bt := g.typeOf(x.X)
		if t := g.typeOf(x.X); t != nil && t.Kind == types.KindBool {
			v, _ := g.expr(x.X)
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = xor i1 ", v, ", true"))
			return r, types.Bool
		}
		_ = bt
		b := g.cond(x.X)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = xor i1 ", b, ", true"))
		return r, types.Bool
	case "-":
		v, vt := g.expr(x.X)
		if vt.Kind == types.KindF64 {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = fneg double ", v))
			return r, vt
		}
		if vt.Kind == types.KindDecimal {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_neg(ptr ", v, ")"))
			g.dropRef(v)
			return r, vt
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = sub ", g.llType(vt), " 0, ", v))
		return r, vt
	case "+":
		v, vt := g.expr(x.X)
		return v, vt
	case "~":
		v, vt := g.expr(x.X)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = xor ", g.llType(vt), " ", v, ", -1"))
		return r, vt
	case "&":
		if ref := g.info.FuncRefs[x]; ref != nil {
			if ref.Member && ref.Func != nil {
				// `&Class::method` is an unbound member function reference:
				// wrap the method thunk in a closure with a null env; the
				// receiver is bound later at the `obj.*ref` call site.
				thunk := g.methodThunk(ref.Func)
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", thunk, ", ptr null, ptr null)"))
				return r, g.typeOf(x)
			}
			if ref.Func != nil {
				if ref.Func.Receiver != nil && !ref.Func.IsStatic {
					thunk := g.methodThunk(ref.Func)
					r := c.temp()
					c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", thunk, ", ptr null, ptr null)"))
					return r, g.typeOf(x)
				}
				return g.makeClosure(ref.Func, false, "", nil), g.typeOf(x)
			}
		}
		// Address-of: return the variable/field storage address.
		if addr, at, _ := g.lvalue(x.X); addr != "" {
			if isRefType(at) {
				// Reference types live on the heap; &x yields the heap object pointer.
				v := c.temp()
				c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", addr))
				return v, types.Pointer(at)
			}
			return addr, types.Pointer(at)
		}
		v, vt := g.expr(x.X)
		box := g.boxValue(v, vt)
		return box, g.typeOf(x)
	case "*":
		ptr, _ := g.expr(x.X)
		elemT := g.typeOf(x)
		if isRefType(elemT) {
			// The pointer directly addresses a heap object; return an owned handle.
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", ptr, ")"))
			return ptr, elemT
		}
		val := g.loadFromAddr(ptr, elemT)
		return val, elemT
	case "++", "--":
		return g.emitUpdate(&ast.UpdateExpr{Op: x.Op, X: x.X, Postfix: false})
	}
	return "null", g.typeOf(x)
}

func (g *gen) emitUpdate(x *ast.UpdateExpr) (string, *types.Type) {
	c := g.curFn
	addr, t, _ := g.lvalue(x.X)
	if addr == "" {
		v, vt := g.expr(x.X)
		return v, vt
	}
	lt := g.llType(t)
	old := c.temp()
	c.emit(xm.StringCat("  ", old, " = load ", lt, ", ptr ", addr))
	var nv string
	if lt == "double" {
		nv = c.temp()
		op := "fadd"
		if x.Op == "--" {
			op = "fsub"
		}
		c.emit(xm.StringCat("  ", nv, " = ", op, " double ", old, ", 1.0"))
	} else {
		nv = c.temp()
		op := "add"
		if x.Op == "--" {
			op = "sub"
		}
		c.emit(xm.StringCat("  ", nv, " = ", op, " ", lt, " ", old, ", 1"))
	}
	c.emit(xm.StringCat("  store ", lt, " ", nv, ", ptr ", addr))
	if x.Postfix {
		return old, t
	}
	return nv, t
}

// ---------------------------------------------------------------------------
// Binary / assign / ternary
// ---------------------------------------------------------------------------

func (g *gen) emitBinary(x *ast.BinaryExpr) (string, *types.Type) {
	c := g.curFn
	// Operator overload.
	if fi := g.info.BinOps[x]; fi != nil {
		lt := g.typeOf(x.L)
		lv, lvt := g.expr(x.L)
		rv, rvt := g.expr(x.R)
		if lt != nil && fi.Receiver != nil && g.typeDefOfType(lvt) != fi.Receiver && types.Equal(rvt, fi.Receiver.Sem) {
			lv, rv = rv, lv
			lvt, rvt = rvt, lvt
		}
		if fi.Receiver != nil && !types.Equal(lvt, fi.Receiver.Sem) {
			// Static operator with both operands as params.
			args := []string{}
			argTs := []*types.Type{}
			if isRefType(lvt) {
				args = append(args, g.boxValue(lv, lvt))
				argTs = append(argTs, lvt)
			} else {
				args = append(args, g.boxValue(lv, lvt))
				argTs = append(argTs, lvt)
			}
			args = append(args, g.boxValue(rv, rvt))
			argTs = append(argTs, rvt)
			res, resT := g.callFunc(fi, "", args, x, false)
			g.dropTmp(lv, lvt)
			g.dropTmp(rv, rvt)
			return res, resT
		}
		var args []string
		var argTs []*types.Type
		args = append(args, g.boxValue(rv, rvt))
		argTs = append(argTs, rvt)
		res, resT := g.callFunc(fi, lv, args, x, false)
		g.dropTmp(lv, lvt)
		g.dropTmp(rv, rvt)
		return res, resT
	}
	switch x.Op {
	case "&&", "||":
		return g.emitShortCircuit(x)
	case "??":
		return g.emitCoalesce(x)
	}
	rt := g.typeOf(x)
	switch x.Op {
	case "==", "!=", "<", "<=", ">", ">=":
		return g.emitCompare(x)
	}
	lv, lvt := g.expr(x.L)
	rv, rvt := g.expr(x.R)
	// String concatenation.
	if x.Op == "+" && ((lvt != nil && lvt.Kind == types.KindString) || (rvt != nil && rvt.Kind == types.KindString)) {
		ls := g.toStringValue(lv, lvt)
		rs := g.toStringValue(rv, rvt)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_concat(ptr ", ls, ", ptr ", rs, ")"))
		g.dropTmp(ls, types.String)
		g.dropTmp(rs, types.String)
		if lvt != nil && lvt.Kind == types.KindString {
			g.dropTmp(lv, lvt)
		}
		if rvt != nil && rvt.Kind == types.KindString {
			g.dropTmp(rv, rvt)
		}
		return r, types.String
	}
	// Decimal operations.
	if (lvt != nil && lvt.Kind == types.KindDecimal) || (rvt != nil && rvt.Kind == types.KindDecimal) {
		ln := g.toDecimal(lv, lvt)
		rn := g.toDecimal(rv, rvt)
		fn := ""
		switch x.Op {
		case "+":
			fn = "xm_dec_add"
		case "-":
			fn = "xm_dec_sub"
		case "*":
			fn = "xm_dec_mul"
		case "/":
			fn = "xm_dec_div"
		case "%":
			fn = "xm_dec_mod"
		}
		if fn != "" {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", ln, ", ptr ", rn, ")"))
			g.dropRef(ln)
			g.dropRef(rn)
			return r, types.Decimal
		}
	}
	resT := rt
	if resT == nil || resT.Kind == types.KindUnknown {
		resT = promoteType(lvt, rvt)
	}
	// Normalize integer operands to result type.
	lv = g.convert(lv, lvt, resT, x.L)
	rv = g.convert(rv, rvt, resT, x.R)
	if resT.Kind == types.KindF64 {
		r := c.temp()
		switch x.Op {
		case "+":
			c.emit(xm.StringCat("  ", r, " = fadd double ", lv, ", ", rv))
		case "-":
			c.emit(xm.StringCat("  ", r, " = fsub double ", lv, ", ", rv))
		case "*":
			c.emit(xm.StringCat("  ", r, " = fmul double ", lv, ", ", rv))
		case "/":
			c.emit(xm.StringCat("  ", r, " = fdiv double ", lv, ", ", rv))
		case "%":
			c.emit(xm.StringCat("  ", r, " = call double @xm_fmod(double ", lv, ", double ", rv, ")"))
		}
		return r, resT
	}
	lt := g.llType(resT)
	if lt == "void" || lt == "ptr" {
		lt = "i64"
	}
	signed := resT.Kind != types.KindUint && resT.Kind != types.KindByte
	r := c.temp()
	switch x.Op {
	case "+":
		c.emit(xm.StringCat("  ", r, " = add ", lt, " ", lv, ", ", rv))
	case "-":
		c.emit(xm.StringCat("  ", r, " = sub ", lt, " ", lv, ", ", rv))
	case "*":
		c.emit(xm.StringCat("  ", r, " = mul ", lt, " ", lv, ", ", rv))
	case "/":
		op := "sdiv"
		if !signed {
			op = "udiv"
		}
		c.emit(xm.StringCat("  ", r, " = ", op, " ", lt, " ", lv, ", ", rv))
	case "%":
		op := "srem"
		if !signed {
			op = "urem"
		}
		c.emit(xm.StringCat("  ", r, " = ", op, " ", lt, " ", lv, ", ", rv))
	case "&":
		c.emit(xm.StringCat("  ", r, " = and ", lt, " ", lv, ", ", rv))
	case "|":
		c.emit(xm.StringCat("  ", r, " = or ", lt, " ", lv, ", ", rv))
	case "^":
		c.emit(xm.StringCat("  ", r, " = xor ", lt, " ", lv, ", ", rv))
	case "<<":
		c.emit(xm.StringCat("  ", r, " = shl ", lt, " ", lv, ", ", rv))
	case ">>":
		op := "ashr"
		if !signed {
			op = "lshr"
		}
		c.emit(xm.StringCat("  ", r, " = ", op, " ", lt, " ", lv, ", ", rv))
	default:
		return lv, resT
	}
	return r, resT
}

func promoteType(a, b *types.Type) *types.Type {
	if a == nil || a.Kind == types.KindUnknown {
		if b == nil {
			return types.I64
		}
		return b
	}
	if b == nil || b.Kind == types.KindUnknown {
		return a
	}
	if a.Kind == types.KindF64 || b.Kind == types.KindF64 {
		return types.F64
	}
	if a.IntBits() >= b.IntBits() {
		return a
	}
	return b
}

func (g *gen) emitShortCircuit(x *ast.BinaryExpr) (string, *types.Type) {
	c := g.curFn
	resSlot := c.temp()
	c.emit(xm.StringCat("  ", resSlot, " = alloca i1"))
	if x.Op == "&&" {
		lb := g.cond(x.L)
		rhsL := c.label("and_rhs")
		falseL := c.label("and_false")
		endL := c.label("and_end")
		c.emit(xm.StringCat("  br i1 ", lb, ", label %", rhsL, ", label %", falseL))
		c.emit(xm.StringCat(rhsL, ":"))
		c.terminated = false
		rb := g.cond(x.R)
		c.emit(xm.StringCat("  store i1 ", rb, ", ptr ", resSlot))
		c.emit(xm.StringCat("  br label %", endL))
		c.terminated = true
		c.emit(xm.StringCat(falseL, ":"))
		c.terminated = false
		c.emit(xm.StringCat("  store i1 false, ptr ", resSlot))
		c.emit(xm.StringCat("  br label %", endL))
		c.terminated = true
		c.emit(xm.StringCat(endL, ":"))
		c.terminated = false
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = load i1, ptr ", resSlot))
		return r, types.Bool
	}
	lb := g.cond(x.L)
	rhsL := c.label("or_rhs")
	trueL := c.label("or_true")
	endL := c.label("or_end")
	c.emit(xm.StringCat("  br i1 ", lb, ", label %", trueL, ", label %", rhsL))
	c.emit(xm.StringCat(rhsL, ":"))
	c.terminated = false
	rb := g.cond(x.R)
	c.emit(xm.StringCat("  store i1 ", rb, ", ptr ", resSlot))
	c.emit(xm.StringCat("  br label %", endL))
	c.terminated = true
	c.emit(xm.StringCat(trueL, ":"))
	c.terminated = false
	c.emit(xm.StringCat("  store i1 true, ptr ", resSlot))
	c.emit(xm.StringCat("  br label %", endL))
	c.terminated = true
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load i1, ptr ", resSlot))
	return r, types.Bool
}

func (g *gen) emitCoalesce(x *ast.BinaryExpr) (string, *types.Type) {
	c := g.curFn
	resT := g.typeOf(x)
	if resT == nil || resT.Kind == types.KindUnknown {
		resT = g.typeOf(x.R)
	}
	lt := g.typeOf(x.L)
	slot := c.temp()
	ltLL := g.llType(resT)
	if ltLL == "void" {
		ltLL = "ptr"
	}
	c.emit(xm.StringCat("  ", slot, " = alloca ", ltLL))
	var hasSlot string
	c.emit(xm.StringCat("  store ", ltLL, " ", zeroLL(ltLL), ", ptr ", slot))
	hasSlot = c.temp()
	c.emit(xm.StringCat("  ", hasSlot, " = alloca i1"))
	c.emit(xm.StringCat("  store i1 false, ptr ", hasSlot))
	thenL := c.label("coal_then")
	elseL := c.label("coal_else")
	endL := c.label("coal_end")
	if lt != nil && lt.Kind == types.KindOptional {
		lv, _ := g.expr(x.L)
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", lv, ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", has, ", 0"))
		c.emit(xm.StringCat("  br i1 ", b, ", label %", thenL, ", label %", elseL))
		c.emit(xm.StringCat(thenL, ":"))
		c.terminated = false
		data := c.temp()
		c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", lv, ")"))
		u := c.temp()
		if isRefType(resT) {
			c.emit(xm.StringCat("  ", u, " = load ptr, ptr ", data))
			// The stored pointer is owned by the optional; take a reference for
			// the result before the wrapper is released.
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", u, ")"))
		} else {
			ltVal := g.llType(resT)
			if ltVal == "void" {
				ltVal = "ptr"
			}
			c.emit(xm.StringCat("  ", u, " = load ", ltVal, ", ptr ", data))
		}
		c.emit(xm.StringCat("  store ", ltLL, " ", u, ", ptr ", slot))
		c.emit(xm.StringCat("  store i1 true, ptr ", hasSlot))
		c.emit(xm.StringCat("  br label %", endL))
		c.emit(xm.StringCat(elseL, ":"))
		c.terminated = false
		rv, rvt := g.expr(x.R)
		rv = g.convert(rv, rvt, resT, x.R)
		c.emit(xm.StringCat("  store ", ltLL, " ", rv, ", ptr ", slot))
		c.emit(xm.StringCat("  store i1 true, ptr ", hasSlot))
		c.emit(xm.StringCat("  br label %", endL))
		c.emit(xm.StringCat(endL, ":"))
		c.terminated = false
		c.emit(xm.StringCat("  call void @xm_release(ptr ", lv, ")"))
	} else {
		lv, lvt := g.expr(x.L)
		lv2 := g.convert(lv, lvt, resT, x.L)
		if isRefType(resT) {
			c.emit(xm.StringCat("  store ptr ", lv2, ", ptr ", slot))
		} else {
			c.emit(xm.StringCat("  store ", ltLL, " ", lv2, ", ptr ", slot))
		}
		_ = hasSlot
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", ltLL, ", ptr ", slot))
	return r, resT
}

func (g *gen) emitCompare(x *ast.BinaryExpr) (string, *types.Type) {
	c := g.curFn
	lv, lvt := g.expr(x.L)
	rv, rvt := g.expr(x.R)
	op := x.Op
	eq := op == "==" || op == "!="
	// Nil comparisons.
	if (lvt != nil && lvt.Kind == types.KindNil) || (rvt != nil && rvt.Kind == types.KindNil) ||
		(isRefType(lvt) && isRefType(rvt)) || isRefType(lvt) || isRefType(rvt) {
		// Numeric comparison against nil is invalid; assume pointer compare when either is nil/ref.
		if (lvt != nil && lvt.Kind == types.KindOptional) || (rvt != nil && rvt.Kind == types.KindOptional) {
			// optional comparison to nil: use has flag
			var opt string
			var rv2 string
			optT := lvt
			if lvt != nil && lvt.Kind == types.KindOptional {
				opt = lv
				rv2 = rv
			} else {
				opt = rv
				rv2 = lv
				optT = rvt
			}
			_ = optT
			has := c.temp()
			c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", opt, ")"))
			// compare against nil literal (rv2 == null) or underlying value.
			if rv2 == "null" {
				b := c.temp()
				if op == "==" {
					c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", has, ", 0"))
				} else {
					c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", has, ", 0"))
				}
				g.dropRef(lv)
				g.dropRef(rv)
				return b, types.Bool
			}
			g.dropRef(lv)
			g.dropRef(rv)
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", has, ", 0"))
			return b, types.Bool
		}
		if !eq {
			// Ordered comparison on non-string refs: not meaningful, fall back to pointer cmp.
		}
		if lvt != nil && lvt.Kind == types.KindString && rvt != nil && rvt.Kind == types.KindString {
			cmp := c.temp()
			c.emit(xm.StringCat("  ", cmp, " = call i64 @xm_str_cmp(ptr ", lv, ", ptr ", rv, ")"))
			g.dropRef(lv)
			g.dropRef(rv)
			b := c.temp()
			cond := ""
			switch op {
			case "==":
				cond = "eq"
			case "!=":
				cond = "ne"
			case "<":
				cond = "slt"
			case "<=":
				cond = "sle"
			case ">":
				cond = "sgt"
			case ">=":
				cond = "sge"
			}
			c.emit(xm.StringCat("  ", b, " = icmp ", cond, " i64 ", cmp, ", 0"))
			return b, types.Bool
		}
		r1 := c.temp()
		if lv == "null" || rv == "null" {
			// Handle null comparison (nil literal has type ptr).
		}
		cond := "ne"
		if op == "==" {
			cond = "eq"
		} else if op != "!=" {
			cond = "ne"
		}
		c.emit(xm.StringCat("  ", r1, " = icmp ", cond, " ptr ", lv, ", ", rv))
		if isRefType(lvt) {
			g.dropRef(lv)
		}
		if isRefType(rvt) {
			g.dropRef(rv)
		}
		return r1, types.Bool
	}
	// Decimal comparison.
	if (lvt != nil && lvt.Kind == types.KindDecimal) || (rvt != nil && rvt.Kind == types.KindDecimal) {
		ln := g.toDecimal(lv, lvt)
		rn := g.toDecimal(rv, rvt)
		cmp := c.temp()
		c.emit(xm.StringCat("  ", cmp, " = call i64 @xm_dec_cmp(ptr ", ln, ", ptr ", rn, ")"))
		g.dropRef(ln)
		g.dropRef(rn)
		b := c.temp()
		cond := "eq"
		switch op {
		case "==":
			cond = "eq"
		case "!=":
			cond = "ne"
		case "<":
			cond = "slt"
		case "<=":
			cond = "sle"
		case ">":
			cond = "sgt"
		case ">=":
			cond = "sge"
		}
		c.emit(xm.StringCat("  ", b, " = icmp ", cond, " i64 ", cmp, ", 0"))
		return b, types.Bool
	}
	// Unknown/unboxed values.
	if (lvt != nil && lvt.Kind == types.KindUnknown) || (rvt != nil && rvt.Kind == types.KindUnknown) {
		// Box both and compare boxed type ids + native values via conversion.
		if lvt != nil && lvt.Kind == types.KindUnknown && rvt != nil && rvt.Kind == types.KindUnknown {
			ltid := c.temp()
			c.emit(xm.StringCat("  ", ltid, " = call i64 @xm_box_type_id(ptr ", lv, ")"))
			rtid := c.temp()
			c.emit(xm.StringCat("  ", rtid, " = call i64 @xm_box_type_id(ptr ", rv, ")"))
			eqT := c.temp()
			c.emit(xm.StringCat("  ", eqT, " = icmp eq i64 ", ltid, ", ", rtid))
			// Fall back to numeric compare if both i64.
			l64 := c.temp()
			c.emit(xm.StringCat("  ", l64, " = call i64 @xm_box_get_i64(ptr ", lv, ", i64 6)"))
			r64 := c.temp()
			c.emit(xm.StringCat("  ", r64, " = call i64 @xm_box_get_i64(ptr ", rv, ", i64 6)"))
			b := c.temp()
			cond := "eq"
			switch op {
			case "==":
				cond = "eq"
			case "!=":
				cond = "ne"
			case "<":
				cond = "slt"
			case "<=":
				cond = "sle"
			case ">":
				cond = "sgt"
			case ">=":
				cond = "sge"
			}
			c.emit(xm.StringCat("  ", b, " = icmp ", cond, " i64 ", l64, ", ", r64))
			_ = eqT
			g.dropRef(lv)
			g.dropRef(rv)
			return b, types.Bool
		}
	}
	// Numeric comparison.
	rt := promoteType(lvt, rvt)
	lv = g.convert(lv, lvt, rt, x.L)
	rv = g.convert(rv, rvt, rt, x.R)
	lt := g.llType(rt)
	b := c.temp()
	if lt == "double" {
		cond := "oeq"
		switch op {
		case "==":
			cond = "oeq"
		case "!=":
			cond = "one"
		case "<":
			cond = "olt"
		case "<=":
			cond = "ole"
		case ">":
			cond = "ogt"
		case ">=":
			cond = "oge"
		}
		c.emit(xm.StringCat("  ", b, " = fcmp ", cond, " double ", lv, ", ", rv))
		return b, types.Bool
	}
	if lt == "void" || lt == "ptr" {
		lt = "i64"
	}
	signed := rt.Kind != types.KindUint && rt.Kind != types.KindByte
	cond := ""
	switch op {
	case "==":
		cond = "eq"
	case "!=":
		cond = "ne"
	case "<":
		if signed {
			cond = "slt"
		} else {
			cond = "ult"
		}
	case "<=":
		if signed {
			cond = "sle"
		} else {
			cond = "ule"
		}
	case ">":
		if signed {
			cond = "sgt"
		} else {
			cond = "ugt"
		}
	case ">=":
		if signed {
			cond = "sge"
		} else {
			cond = "uge"
		}
	}
	c.emit(xm.StringCat("  ", b, " = icmp ", cond, " ", lt, " ", lv, ", ", rv))
	return b, types.Bool
}

func (g *gen) emitTernary(x *ast.TernaryExpr) (string, *types.Type) {
	c := g.curFn
	condv := g.cond(x.Cond)
	resT := g.typeOf(x)
	lt := g.llType(resT)
	if lt == "void" {
		lt = "ptr"
	}
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
	thenL := c.label("tern_then")
	elseL := c.label("tern_else")
	endL := c.label("tern_end")
	c.emit(xm.StringCat("  br i1 ", condv, ", label %", thenL, ", label %", elseL))
	c.emit(xm.StringCat(thenL, ":"))
	c.terminated = false
	tv, tt := g.expr(x.Then)
	tv = g.convert(tv, tt, resT, x.Then)
	c.emit(xm.StringCat("  store ", lt, " ", tv, ", ptr ", slot))
	endThenL := c.label("tern_end_then")
	c.emit(xm.StringCat("  br label %", endL))
	c.emit(xm.StringCat(elseL, ":"))
	c.terminated = false
	ev, et := g.expr(x.Else)
	ev = g.convert(ev, et, resT, x.Else)
	c.emit(xm.StringCat("  store ", lt, " ", ev, ", ptr ", slot))
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", endL))
	}
	_ = endThenL
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", slot))
	return r, resT
}

func (g *gen) emitAssign(x *ast.AssignExpr) (string, *types.Type) {
	c := g.curFn
	if x.Op == "=" {
		// Destructuring assignment? Handled at stmt level.
		addr, t, _ := g.lvalue(x.L)
		if addr == "" {
			// Maybe plain variable by name fallback.
			if id, ok := x.L.(*ast.Ident); ok {
				if sl := g.lookupSlot(id.Name); sl != nil {
					addr = sl.ptr
					t = sl.t
				}
			}
		}
		rv, rvt := g.expr(x.R)
		rv = g.convert(rv, rvt, t, x.R)
		if addr == "" {
			return rv, t
		}
		if isRefType(t) {
			old := c.temp()
			c.emit(xm.StringCat("  ", old, " = load ptr, ptr ", addr))
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", rv, ")"))
			c.emit(xm.StringCat("  store ptr ", rv, ", ptr ", addr))
			c.emit(xm.StringCat("  call void @xm_release(ptr ", old, ")"))
			// Returned value is an extra retained ref (matching expression semantics).
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", rv, ")"))
			return rv, t
		}
		ltll := g.llType(t)
		if ltll == "void" {
			ltll = "ptr"
		}
		c.emit(xm.StringCat("  store ", ltll, " ", rv, ", ptr ", addr))
		return rv, t
	}
	// Compound assignments.
	op := strings.TrimSuffix(x.Op, "=")
	bin := &ast.BinaryExpr{Base: x.Base, Op: op, L: x.L, R: x.R}
	// Rewrite as `L = L op R`; lower L value.
	addr, t, _ := g.lvalue(x.L)
	if addr == "" {
		v, vt := g.expr(x.L)
		rv, rvt := g.expr(x.R)
		res, resT := g.binaryValues(op, v, vt, rv, rvt, t, x.R)
		return res, resT
	}
	lv := g.loadFromAddr(addr, t)
	rv, rvt := g.expr(x.R)
	res, resT := g.binaryValues(op, lv, t, rv, rvt, t, x.R)
	_ = bin
	res = g.convert(res, resT, t, x.R)
	if isRefType(t) {
		old := c.temp()
		c.emit(xm.StringCat("  ", old, " = load ptr, ptr ", addr))
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", res, ")"))
		c.emit(xm.StringCat("  store ptr ", res, ", ptr ", addr))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", old, ")"))
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", res, ")"))
		return res, t
	}
	ltll := g.llType(t)
	c.emit(xm.StringCat("  store ", ltll, " ", res, ", ptr ", addr))
	return res, t
}

// binaryValues applies a binary operator to already-evaluated values.
func (g *gen) binaryValues(op, lv string, lvt *types.Type, rv string, rvt *types.Type, targetT *types.Type, rNode ast.Expr) (string, *types.Type) {
	c := g.curFn
	if op == "+" && lvt != nil && lvt.Kind == types.KindString {
		rs := g.toStringValue(rv, rvt)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_concat(ptr ", lv, ", ptr ", rs, ")"))
		g.dropRef(lv)
		g.dropTmp(rs, types.String)
		g.dropTmp(rv, rvt)
		return r, types.String
	}
	if lvt != nil && lvt.Kind == types.KindDecimal {
		rn := g.toDecimal(rv, rvt)
		fn := "xm_dec_add"
		switch op {
		case "-":
			fn = "xm_dec_sub"
		case "*":
			fn = "xm_dec_mul"
		case "/":
			fn = "xm_dec_div"
		case "%":
			fn = "xm_dec_mod"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", lv, ", ptr ", rn, ")"))
		g.dropRef(lv)
		g.dropRef(rn)
		return r, types.Decimal
	}
	resT := targetT
	if resT == nil || resT.Kind == types.KindUnknown {
		resT = promoteType(lvt, rvt)
	}
	if resT.Kind == types.KindF64 {
		rn := g.convert(rv, rvt, resT, rNode)
		r := c.temp()
		fn := map[string]string{"+": "fadd", "-": "fsub", "*": "fmul", "/": "fdiv"}[op]
		if fn != "" {
			c.emit(xm.StringCat("  ", r, " = ", fn, " double ", lv, ", ", rn))
			return r, resT
		}
		c.emit(xm.StringCat("  ", r, " = call double @xm_fmod(double ", lv, ", double ", rn, ")"))
		return r, resT
	}
	lt := g.llType(resT)
	if lt == "void" || lt == "ptr" {
		lt = "i64"
	}
	rn := g.convert(rv, rvt, resT, rNode)
	signed := resT.Kind != types.KindUint && resT.Kind != types.KindByte
	r := c.temp()
	switch op {
	case "+":
		c.emit(xm.StringCat("  ", r, " = add ", lt, " ", lv, ", ", rn))
	case "-":
		c.emit(xm.StringCat("  ", r, " = sub ", lt, " ", lv, ", ", rn))
	case "*":
		c.emit(xm.StringCat("  ", r, " = mul ", lt, " ", lv, ", ", rn))
	case "/":
		o := "sdiv"
		if !signed {
			o = "udiv"
		}
		c.emit(xm.StringCat("  ", r, " = ", o, " ", lt, " ", lv, ", ", rn))
	case "%":
		o := "srem"
		if !signed {
			o = "urem"
		}
		c.emit(xm.StringCat("  ", r, " = ", o, " ", lt, " ", lv, ", ", rn))
	case "&":
		c.emit(xm.StringCat("  ", r, " = and ", lt, " ", lv, ", ", rn))
	case "|":
		c.emit(xm.StringCat("  ", r, " = or ", lt, " ", lv, ", ", rn))
	case "^":
		c.emit(xm.StringCat("  ", r, " = xor ", lt, " ", lv, ", ", rn))
	case "<<":
		c.emit(xm.StringCat("  ", r, " = shl ", lt, " ", lv, ", ", rn))
	case ">>":
		o := "ashr"
		if !signed {
			o = "lshr"
		}
		c.emit(xm.StringCat("  ", r, " = ", o, " ", lt, " ", lv, ", ", rn))
	default:
		return lv, resT
	}
	return r, resT
}

// ---------------------------------------------------------------------------
// Conversions
// ---------------------------------------------------------------------------

// convert converts a value of type src to dst, inserting numeric casts or
// boxing/unboxing as needed.
func (g *gen) convert(val string, src, dst *types.Type, node ast.Expr) string {
	if dst == nil || src == nil {
		return val
	}
	if src.Kind == dst.Kind {
		if src.Kind == types.KindBool {
			return val
		}
		if isRefType(src) || isRefType(dst) {
			if src.Kind != types.KindUnknown && dst.Kind == types.KindOptional {
				// src -> optional<src> happens at call/return sites.
			}
			return val
		}
		if src.IntBits() == dst.IntBits() && src.Name == dst.Name {
			return val
		}
	}
	if types.Equal(src, dst) {
		return val
	}
	// unknown -> concrete: unbox.
	if src.Kind == types.KindUnknown {
		if dst.Kind == types.KindUnknown {
			return val
		}
		return g.unboxValue(val, dst)
	}
	// concrete -> unknown: box.
	if dst.Kind == types.KindUnknown {
		return g.boxValue(val, src)
	}
	// numeric -> decimal: call the decimal constructors instead of emitting
	// integer/float casts to the decimal pointer representation.
	if dst.Kind == types.KindDecimal {
		return g.toDecimal(val, src)
	}
	// numeric conversions.
	if src.IsNumeric() && dst.IsNumeric() {
		sl, dl := g.llType(src), g.llType(dst)
		if sl == dl {
			return val
		}
		if sl == "double" && dl != "double" {
			t := g.curFn.temp()
			if dst.IntBits() <= 32 && (dst.Kind == types.KindInt || dst.Kind == types.KindUint) {
				c := g.curFn
				c.emit(xm.StringCat("  ", t, " = fptosi double ", val, " to ", dl))
				return t
			}
			c := g.curFn
			if dst.Kind == types.KindUint {
				c.emit(xm.StringCat("  ", t, " = fptoui double ", val, " to ", dl))
			} else {
				c.emit(xm.StringCat("  ", t, " = fptosi double ", val, " to ", dl))
			}
			return t
		}
		if dl == "double" {
			c := g.curFn
			t := c.temp()
			if src.Kind == types.KindUint || src.Kind == types.KindByte {
				c.emit(xm.StringCat("  ", t, " = uitofp ", sl, " ", val, " to double"))
			} else {
				c.emit(xm.StringCat("  ", t, " = sitofp ", sl, " ", val, " to double"))
			}
			return t
		}
		c := g.curFn
		t := c.temp()
		signed := src.Kind == types.KindInt
		if g.intBitsOf(sl) > g.intBitsOf(dl) {
			op := "trunc"
			_ = signed
			c.emit(xm.StringCat("  ", t, " = ", op, " ", sl, " ", val, " to ", dl))
		} else {
			op := "zext"
			if signed {
				op = "sext"
			}
			c.emit(xm.StringCat("  ", t, " = ", op, " ", sl, " ", val, " to ", dl))
		}
		return t
	}
	// nil -> optional<T>: construct an empty optional.
	if src.Kind == types.KindNil && dst.Kind == types.KindOptional {
		elem := dst.Elem
		sz := int64(8)
		ref := int64(0)
		if elem != nil {
			if isRefType(elem) {
				ref = 1
			} else if s := typeSize(elem); s > 0 {
				sz = s
			}
		}
		r := g.curFn.temp()
		c := g.curFn
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 ", xm.I(sz), ", i64 ", xm.I(ref), ", ptr null)"))
		return r
	}
	// nil assigned to a reference or pointer type is a null pointer; keep it
	// from falling through to string/numeric conversion paths.
	if src.Kind == types.KindNil && (isRefType(dst) || dst.Kind == types.KindPointer) {
		return "null"
	}
	// string conversions.
	if dst.Kind == types.KindString && src.Kind != types.KindString && src.Kind != types.KindUnknown {
		return g.toStringValue(val, src)
	}
	// scalar -> optional wrap.
	if dst.Kind == types.KindOptional {
		return g.wrapOptional(val, src, dst)
	}
	// optional -> scalar unwrap.
	if src.Kind == types.KindOptional {
		return g.unwrapOptional(val, dst)
	}
	// bool -> integer.
	if src.Kind == types.KindBool && dst.IsNumeric() {
		c := g.curFn
		t := c.temp()
		c.emit(xm.StringCat("  ", t, " = zext i1 ", val, " to ", g.llType(dst)))
		return t
	}
	if src.IsNumeric() && dst.Kind == types.KindBool {
		c := g.curFn
		lt := g.llType(src)
		if lt == "double" {
			t := c.temp()
			c.emit(xm.StringCat("  ", t, " = fcmp une double ", val, ", 0.0"))
			return t
		}
		t := c.temp()
		c.emit(xm.StringCat("  ", t, " = icmp ne ", lt, " ", val, ", ", zeroLL(lt)))
		return t
	}
	// T -> Promise<T>: wrap a resolved promise for async returns.
	if dst.Kind == types.KindPromise && src.Kind != types.KindPromise {
		elem := dst.Elem
		if elem == nil {
			elem = src
		}
		inner := val
		if elem.Kind != types.KindVoid && src.Kind != types.KindUnknown && !types.Equal(src, elem) {
			inner = g.convert(val, src, elem, node)
		}
		return g.wrapPromise(inner, elem)
	}
	// pointer/reference conversions (upcast, interface).
	if isRefType(src) && isRefType(dst) {
		return val
	}
	return val
}

func (g *gen) wrapPromise(val string, elem *types.Type) string {
	c := g.curFn
	var box string
	if elem == nil || elem.Kind == types.KindVoid {
		box = "null"
	} else {
		if val == "" {
			val = zeroLL(g.llType(elem))
		}
		box = g.boxValue(val, elem)
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_promise_resolve(ptr ", box, ")"))
	if box != "null" && box != val {
		g.dropRef(box)
	}
	return r
}

func (g *gen) intBitsOf(lt string) int {
	switch lt {
	case "i1", "i8":
		return 8
	case "i16":
		return 16
	case "i32":
		return 32
	case "i64", "ptr":
		return 64
	case "i128":
		return 128
	}
	return 64
}

func (g *gen) toStringValue(val string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	switch t.Kind {
	case types.KindString:
		return val
	case types.KindUnknown:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_to_string_public(ptr ", val, ")"))
		return r
	case types.KindBool:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i1 ", val, " to i64"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_bool(i64 ", i, ")"))
		return r
	case types.KindF64:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_f64(double ", val, ")"))
		return r
	case types.KindChar:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_char(i64 ", g.toI64(val, t), ")"))
		return r
	case types.KindDecimal:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_to_str(ptr ", val, ")"))
		return r
	case types.KindUint, types.KindByte:
		ext := g.extendTo64(val, t, false)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_u64(i64 ", ext, ")"))
		return r
	case types.KindEnum:
		r := c.temp()
		tid := runtimeTypeID(t)
		ext := g.extendTo64(val, t, true)
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_enum_to_string(i64 ", xm.I(tid), ", i64 ", ext, ")"))
		return r
	case types.KindInt:
		ext := g.extendTo64(val, t, true)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_i64(i64 ", ext, ")"))
		return r
	default:
		if isRefType(t) {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_obj_to_string(ptr ", val, ")"))
			return r
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_i64(i64 ", val, ")"))
		return r
	}
}

func (g *gen) extendTo64(val string, t *types.Type, signed bool) string {
	c := g.curFn
	lt := g.llType(t)
	if lt == "i64" {
		return val
	}
	if lt == "double" {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = fptosi double ", val, " to i64"))
		return r
	}
	r := c.temp()
	op := "sext"
	if !signed {
		op = "zext"
	}
	c.emit(xm.StringCat("  ", r, " = ", op, " ", lt, " ", val, " to i64"))
	return r
}

func (g *gen) convertInt64To(raw string, t *types.Type) string {
	c := g.curFn
	lt := g.llType(t)
	if lt == "i64" {
		return raw
	}
	if lt == "ptr" || lt == "void" {
		return raw
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = trunc i64 ", raw, " to ", lt))
	return r
}

func (g *gen) toI64(val string, t *types.Type) string {
	if t == nil {
		return val
	}
	if t.Kind == types.KindBool {
		c := g.curFn
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = zext i1 ", val, " to i64"))
		return r
	}
	lt := g.llType(t)
	if lt == "i64" {
		return val
	}
	if lt == "double" {
		c := g.curFn
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = fptosi double ", val, " to i64"))
		return r
	}
	c := g.curFn
	r := c.temp()
	op := "sext"
	if t.Kind == types.KindUint || t.Kind == types.KindByte {
		op = "zext"
	}
	c.emit(xm.StringCat("  ", r, " = ", op, " ", lt, " ", val, " to i64"))
	return r
}

func (g *gen) emptyOptional(dst *types.Type) string {
	c := g.curFn
	elem := dst.Elem
	sz := int64(8)
	ref := int64(0)
	if elem != nil {
		if isRefType(elem) {
			ref = 1
		} else if s := typeSize(elem); s > 0 {
			sz = s
		}
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 ", xm.I(sz), ", i64 ", xm.I(ref), ", ptr null)"))
	return r
}

// releaseExplicit emits an unconditional release for an owned reference value.
func (g *gen) releaseExplicit(val string) {
	g.dropRef(val)
}

// loadOptionalElement loads the inner value of an optional reference and returns
// an owned result. For reference element types (struct/class/string/...) the
// inline data holds a pointer to the object; it is retained so the caller can
// safely release the optional wrapper afterwards.
func (g *gen) loadOptionalElement(opt string, optT *types.Type) (string, *types.Type) {
	c := g.curFn
	elem := optT.Elem
	if elem == nil {
		elem = types.Unknown
	}
	data := c.temp()
	c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", opt, ")"))
	lt := g.llType(elem)
	if lt == "void" {
		lt = "ptr"
	}
	inner := c.temp()
	c.emit(xm.StringCat("  ", inner, " = load ", lt, ", ptr ", data))
	if isRefType(elem) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", inner, ")"))
	}
	return inner, elem
}

// unwrapOptionalOwned unpacks an optional receiver into an owned inner value and
// releases the optional wrapper, keeping reference counts balanced.
func (g *gen) unwrapOptionalOwned(opt string, optT *types.Type) (string, *types.Type) {
	inner, elemT := g.loadOptionalElement(opt, optT)
	g.dropRef(opt)
	return inner, elemT
}

// emitOptionalCall lowers `recv?.method(...)` (optional chaining on method calls).
// It short-circuits when the receiver is nil or an empty optional, and wraps
// value-type results into optional<T>.
func (g *gen) emitOptionalCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	recvExpr := ci.RecvExpr
	if recvExpr == nil {
		if me, ok := x.Fun.(*ast.MemberExpr); ok {
			recvExpr = me.X
		}
	}
	innerResT := ci.Type
	if innerResT == nil {
		innerResT = resT
		if innerResT != nil && innerResT.Kind == types.KindOptional {
			innerResT = innerResT.Elem
		}
	}
	recv, recvT := g.expr(recvExpr)
	optionalRecv := recvT != nil && recvT.Kind == types.KindOptional && recvT.Elem != nil
	// Unwrap optional receiver only when the method is defined on the inner
	// type. Optional-specific methods (has_value, value_or, ...) keep the
	// optional receiver as-is.
	unwrapRecv := optionalRecv && (ci.RecvType == nil || ci.RecvType.Kind != types.KindOptional)
	inner := recv
	innerT := recvT
	var optionalRecvVal string
	if unwrapRecv {
		optionalRecvVal = recv
		elemT := recvT.Elem
		innerT = elemT
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", recv, ")"))
		nonNil := c.temp()
		c.emit(xm.StringCat("  ", nonNil, " = icmp ne i64 ", has, ", 0"))
		slot := c.temp()
		innerLL := g.llType(elemT)
		if innerLL == "void" {
			innerLL = "ptr"
		}
		c.emit(xm.StringCat("  ", slot, " = alloca ", innerLL))
		c.emit(xm.StringCat("  store ", innerLL, " ", zeroLL(innerLL), ", ptr ", slot))
		gotL := c.label("opt_got")
		nilL := c.label("opt_nil")
		doneL := c.label("opt_done")
		c.emit(xm.StringCat("  br i1 ", nonNil, ", label %", gotL, ", label %", nilL))
		c.emit(xm.StringCat(nilL, ":"))
		c.terminated = false
		c.emit(xm.StringCat("  br label %", doneL))
		c.emit(xm.StringCat(gotL, ":"))
		c.terminated = false
		data := c.temp()
		c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", recv, ")"))
		iv := c.temp()
		c.emit(xm.StringCat("  ", iv, " = load ", innerLL, ", ptr ", data))
		if isRefType(elemT) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", iv, ")"))
		}
		c.emit(xm.StringCat("  store ", innerLL, " ", iv, ", ptr ", slot))
		c.emit(xm.StringCat("  br label %", doneL))
		c.emit(xm.StringCat(doneL, ":"))
		c.terminated = false
		inner = c.temp()
		c.emit(xm.StringCat("  ", inner, " = load ", innerLL, ", ptr ", slot))
		g.releaseExplicit(optionalRecvVal)
	}

	// Receiver truthiness: optional unwrapped handled above, otherwise null check.
	var cond string
	if unwrapRecv {
		cond = c.temp()
		c.emit(xm.StringCat("  ", cond, " = icmp ne ptr ", inner, ", null"))
	} else if optionalRecv {
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", recv, ")"))
		cond = c.temp()
		c.emit(xm.StringCat("  ", cond, " = icmp ne i64 ", has, ", 0"))
	} else if isRefType(recvT) || (recvT != nil && recvT.Kind == types.KindPointer) {
		cond = c.temp()
		c.emit(xm.StringCat("  ", cond, " = icmp ne ptr ", recv, ", null"))
	} else {
		// Non-reference receiver cannot be nil: no short-circuit needed.
		return g.dispatchCallInner(x, ci, innerResT)
	}

	lt := g.llType(resT)
	if lt == "void" {
		lt = "ptr"
	}
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
	c.emit(xm.StringCat("  store ", lt, " ", zeroLL(lt), ", ptr ", slot))
	nullL := c.label("optcall_null")
	okL := c.label("optcall_ok")
	endL := c.label("optcall_end")
	c.emit(xm.StringCat("  br i1 ", cond, ", label %", okL, ", label %", nullL))
	c.emit(xm.StringCat(nullL, ":"))
	c.terminated = false
	if resT != nil && resT.Kind == types.KindOptional && resT.Elem != nil {
		eo := g.emptyOptional(resT)
		c.emit(xm.StringCat("  store ptr ", eo, ", ptr ", slot))
	} else {
		c.emit(xm.StringCat("  store ", lt, " ", zeroLL(lt), ", ptr ", slot))
	}
	if !optionalRecv && !unwrapRecv && (isRefType(recvT) || (recvT != nil && recvT.Kind == types.KindPointer)) {
		if recvT.Kind != types.KindPointer && recvT.Kind != types.KindOptional {
			g.releaseExplicit(recv)
		}
	}
	c.emit(xm.StringCat("  br label %", endL))
	c.emit(xm.StringCat(okL, ":"))
	c.terminated = false
	g.chainSet = true
	g.chainRecv = inner
	g.chainRecvT = innerT
	val, vt := g.dispatchCallInner(x, ci, innerResT)
	g.chainSet = false
	if resT != nil && resT.Kind == types.KindOptional && resT.Elem != nil {
		if vt == nil || vt.Kind != types.KindOptional {
			if vt == nil {
				vt = innerResT
			}
			val = g.wrapOptional(val, vt, resT)
		}
		c.emit(xm.StringCat("  store ptr ", val, ", ptr ", slot))
	} else if lt == "void" {
		c.emit(xm.StringCat("  store ptr null, ptr ", slot))
	} else {
		c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", slot))
	}
	c.emit(xm.StringCat("  br label %", endL))
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", slot))
	return r, resT
}

// dispatchCallInner invokes the method/builtin call implementation without the
// optional-chain wrapper (used for the non-null branch of emitOptionalCall).
func (g *gen) dispatchCallInner(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	switch ci.Kind {
	case checker.CallMethod:
		return g.emitMethodCall(x, ci, resT)
	case checker.CallBuiltin:
		if strings.HasPrefix(ci.Builtin, "method:") {
			return g.emitBuiltinMethod(x, ci, strings.TrimPrefix(ci.Builtin, "method:"), resT)
		}
		return g.emitBuiltinCall(x, ci, resT)
	case checker.CallFuncValue:
		return g.emitFuncValueCall(x, ci, resT)
	}
	return g.emitCall(x)
}

func (g *gen) wrapOptional(val string, src, dst *types.Type) string {
	c := g.curFn
	elem := dst.Elem
	if elem == nil {
		elem = src
	}
	if isRefType(elem) {
		if val == "null" || val == "" {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 8, i64 1, ptr null)"))
			return r
		}
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", val, ", ptr ", slot))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 8, i64 1, ptr ", slot, ")"))
		return r
	}
	lt := g.llType(elem)
	if lt == "void" {
		lt = "i64"
	}
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
	c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", slot))
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 ", xm.I(typeSize(elem)), ", i64 0, ptr ", slot, ")"))
	return r
}

func (g *gen) unwrapOptional(val string, dst *types.Type) string {
	c := g.curFn
	data := c.temp()
	c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", val, ")"))
	lt := g.llType(dst)
	if lt == "void" {
		lt = "ptr"
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", data))
	return r
}

func typeSize(t *types.Type) int64 {
	if t == nil {
		return 8
	}
	switch t.Kind {
	case types.KindBool, types.KindByte:
		return 1
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		switch t.IntBits() {
		case 8:
			return 1
		case 16:
			return 2
		case 32:
			return 8 // keep 8-byte slots uniform for runtime optionals of i32
		}
		return 8
	}
	return 8
}

// ---------------------------------------------------------------------------
// Boxing / unboxing (unknown)
// ---------------------------------------------------------------------------

func boxTypeID(t *types.Type) int64 {
	return runtimeTypeID(t)
}

func (g *gen) boxValue(val string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	switch t.Kind {
	case types.KindUnknown, types.KindNil:
		return val
	case types.KindClass, types.KindStruct, types.KindInterface,
		types.KindVector, types.KindArray, types.KindMap, types.KindSet, types.KindOptional,
		types.KindPromise, types.KindFunc, types.KindTuple:
		r := c.temp()
		tid := runtimeTypeID(t)
		if tid == 18 && t.Kind == types.KindFunc {
			tid = 24
		}
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_ref(i64 ", xm.I(tid), ", ptr ", val, ")"))
		return r
	case types.KindString:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_string(ptr ", val, ")"))
		return r
	case types.KindDecimal:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_decimal(ptr ", val, ")"))
		return r
	case types.KindPointer:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_ptr(ptr ", val, ")"))
		return r
	case types.KindBool:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i1 ", val, " to i64"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_bool_i64(i64 ", i, ")"))
		return r
	case types.KindF64:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_f64_v(double ", val, ")"))
		return r
	case types.KindByte:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i8 ", val, " to i64"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_byte(i64 ", i, ")"))
		return r
	case types.KindChar:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i32 ", val, " to i64"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_char_i64(i64 ", i, ")"))
		return r
	case types.KindUint:
		i := g.extendTo64(val, t, false)
		r := c.temp()
		fn := "xm_box_u64"
		switch t.IntBits() {
		case 8:
			fn = "xm_box_u8"
		case 16:
			fn = "xm_box_u16"
		case 32:
			fn = "xm_box_u32"
		}
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(i64 ", i, ")"))
		return r
	}
	// Int kinds and enums -> box with type-specific helper.
	i := g.extendTo64(val, t, true)
	tid := boxTypeID(t)
	r := c.temp()
	switch tid {
	case 5:
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_i32(i64 ", i, ")"))
	case 3:
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_i8(i64 ", i, ")"))
	case 4:
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_i16(i64 ", i, ")"))
	default:
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_i64(i64 ", xm.I(tid), ", i64 ", i, ")"))
	}
	return r
}

func (g *gen) unboxValue(box string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	tid := boxTypeID(t)
	switch t.Kind {
	case types.KindUnknown, types.KindNil:
		return box
	case types.KindPointer:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_get_ref(ptr ", box, ", i64 26)"))
		return r
	case types.KindString, types.KindDecimal, types.KindClass, types.KindStruct,
		types.KindInterface, types.KindVector, types.KindArray, types.KindMap,
		types.KindSet, types.KindOptional, types.KindPromise, types.KindFunc, types.KindTuple:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_get_ref(ptr ", box, ", i64 ", xm.I(tid), ")"))
		return r
	case types.KindF64:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call double @xm_box_get_f64(ptr ", box, ", i64 15)"))
		return r
	case types.KindBool:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_box_get_i64(ptr ", box, ", i64 2)"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call i64 @xm_box_get_i64(ptr ", box, ", i64 ", xm.I(tid), ")"))
	lt := g.llType(t)
	if lt == "i64" {
		return r
	}
	if lt == "i1" {
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b
	}
	out := c.temp()
	c.emit(xm.StringCat("  ", out, " = trunc i64 ", r, " to ", lt))
	return out
}

func (g *gen) boxExpr(e ast.Expr) string {
	v, t := g.expr(e)
	// boxValue retains if ref; the local value ref can be dropped after boxing.
	b := g.boxValue(v, t)
	if isRefType(t) {
		g.dropRef(v)
	}
	return b
}

func (g *gen) boxAll(args []ast.Expr, vals []string, ts []*types.Type) []string {
	out := make([]string, len(vals))
	for i := range vals {
		out[i] = g.boxValue(vals[i], ts[i])
	}
	return out
}

// toDecimal converts a value of type t to an owned Decimal reference.
func (g *gen) toDecimal(val string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	switch t.Kind {
	case types.KindDecimal:
		return val
	case types.KindString:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_str(ptr ", val, ")"))
		return r
	case types.KindF64:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_f64(double ", val, ")"))
		return r
	case types.KindBool:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i1 ", val, " to i64"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_i64(i64 ", i, ")"))
		return r
	default:
		i := g.toI64(val, t)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_i64(i64 ", i, ")"))
		return r
	}
}

// callFunc invokes a possibly-free or possibly-member function with already
// evaluated (and boxed, for member operators) arguments.
func (g *gen) callFunc(fi *checker.FuncInfo, recv string, args []string, node ast.Expr, variadic bool) (string, *types.Type) {
	if fi == nil {
		return "null", types.Unknown
	}
	var callArgs []string
	if fi.Receiver != nil && !fi.IsStatic && recv != "" {
		callArgs = append(callArgs, recv)
	}
	for i, a := range args {
		var pt *types.Type
		if i < len(fi.Params) {
			pt = fi.Params[i].Type
		}
		if pt != nil && pt.Kind != types.KindUnknown {
			a = g.convert(a, types.Unknown, pt, node)
		}
		callArgs = append(callArgs, a)
	}
	res := g.callDirect(fi, callArgs, fi.Result)
	return res, resultTypeOf(fi, fi.Result)
}

// ---------------------------------------------------------------------------
// Templates
// ---------------------------------------------------------------------------

func (g *gen) emitTemplate(x *ast.TemplateExpr) (string, *types.Type) {
	c := g.curFn
	var acc string
	for i, p := range x.Parts {
		var part string
		if sl, ok := p.(*ast.StringLit); ok {
			part = g.stringGlobal(sl.Value)
			if i > 0 && acc != "" {
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_concat(ptr ", acc, ", ptr ", part, ")"))
				acc = r
			} else {
				acc = part
			}
			continue
		}
		sv, st := g.expr(p)
		str := g.toStringValue(sv, st)
		if i > 0 && acc != "" {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_concat(ptr ", acc, ", ptr ", str, ")"))
			acc = r
		} else {
			acc = str
		}
	}
	if acc == "" {
		acc = g.stringGlobal("")
	}
	return acc, types.String
}

// ---------------------------------------------------------------------------
// Member access
// ---------------------------------------------------------------------------

func (g *gen) emitMember(x *ast.MemberExpr) (string, *types.Type) {
	c := g.curFn
	sym := g.info.Members[x]
	if sym == nil {
		sym = g.info.Syms[x]
	}
	resT := g.typeOf(x)
	// Module member.
	if sym != nil {
		switch sym.Kind {
		case checker.SymVar:
			if sym.Var != nil {
				if sym.Var.Global || sym.Var.Static {
					return g.loadGlobal(sym.Var)
				}
			}
		case checker.SymEnumMember:
			if sym.EnumMem != nil {
				t := resT
				if t == nil {
					t = types.I32
				}
				lt := g.llType(t)
				if lt == "i1" {
					if sym.EnumMem.Value != 0 {
						return "true", t
					}
					return "false", t
				}
				return xm.I(sym.EnumMem.Value), t
			}
		case checker.SymField:
			if sym.Field != nil {
				if sym.Field.Static {
					if a, t := g.staticFieldAddr(sym.Field); a != "" {
						return g.loadFromAddr(a, t), t
					}
				}
				obj, ot := g.expr(x.X)
				isPtr := ot != nil && ot.Kind == types.KindPointer
				recvOptional := ot != nil && ot.Kind == types.KindOptional && ot.Elem != nil
				if recvOptional {
					elemT := ot.Elem
					if x.Optional {
						// Optional receiver in a `?.` chain: verify it has a value
						// before unpacking (xm_opt_data fatals on an empty optional).
						// If empty, obj becomes null and the ?. branch below yields an
						// empty result without dereferencing.
						has := c.temp()
						c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", obj, ")"))
						nonNil := c.temp()
						c.emit(xm.StringCat("  ", nonNil, " = icmp ne i64 ", has, ", 0"))
						objSlot := c.temp()
						c.emit(xm.StringCat("  ", objSlot, " = alloca ptr"))
						c.emit(xm.StringCat("  store ptr null, ptr ", objSlot))
						gotL := c.label("opt_got")
						nilL := c.label("opt_nil")
						doneL := c.label("opt_done")
						c.emit(xm.StringCat("  br i1 ", nonNil, ", label %", gotL, ", label %", nilL))
						c.emit(xm.StringCat(nilL, ":"))
						c.terminated = false
						c.emit(xm.StringCat("  br label %", doneL))
						c.emit(xm.StringCat(gotL, ":"))
						c.terminated = false
						data := c.temp()
						c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", obj, ")"))
						inner := c.temp()
						// For reference element types (struct/class/string), the inline
						// data slot stores the object pointer; retain it so releasing the
						// optional wrapper (done below) does not free the inner object.
						c.emit(xm.StringCat("  ", inner, " = load ptr, ptr ", data))
						if isRefType(elemT) {
							c.emit(xm.StringCat("  call void @xm_retain(ptr ", inner, ")"))
						}
						c.emit(xm.StringCat("  store ptr ", inner, ", ptr ", objSlot))
						c.emit(xm.StringCat("  br label %", doneL))
						c.emit(xm.StringCat(doneL, ":"))
						c.terminated = false
						obj = c.temp()
						c.emit(xm.StringCat("  ", obj, " = load ptr, ptr ", objSlot))
						ot = elemT
						isPtr = false
						// `obj` is owned (retained above) and released after use below.
					} else {
						inner, eT := g.loadOptionalElement(obj, elemT)
						g.dropRef(obj)
						obj = inner
						ot = eT
						isPtr = false
					}
				}
				if x.Optional {
					// ?. chain: obj may be null -> return null.
					isNil := c.temp()
					c.emit(xm.StringCat("  ", isNil, " = icmp eq ptr ", obj, ", null"))
					thenL := c.label("opt_null")
					elseL := c.label("opt_ok")
					endL := c.label("opt_end")
					slot := c.temp()
					lt := g.llType(resT)
					if lt == "void" {
						lt = "ptr"
					}
					c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
					c.emit(xm.StringCat("  store ", lt, " ", zeroLL(lt), ", ptr ", slot))
					c.emit(xm.StringCat("  br i1 ", isNil, ", label %", thenL, ", label %", elseL))
					c.emit(xm.StringCat(thenL, ":"))
					c.terminated = false
					c.emit(xm.StringCat("  br label %", endL))
					c.emit(xm.StringCat(elseL, ":"))
					c.terminated = false
					td := sym.Field.Owner
					if td == nil {
						td = g.typeDefOfType(ot)
					}
					off := g.fieldOffset(td, sym.Field)
					fp := c.temp()
					c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
					ft := g.subst(sym.Field.Type)
					vv := g.loadFromAddr(fp, ft)
					if resT != nil && resT.Kind == types.KindOptional && resT.Elem != nil {
						inner := vv
						vv = g.wrapOptional(inner, ft, resT)
						if isRefType(ft) {
							g.dropTmp(inner, ft)
						}
					}
					c.emit(xm.StringCat("  store ", lt, " ", vv, ", ptr ", slot))
					c.emit(xm.StringCat("  br label %", endL))
					c.emit(xm.StringCat(endL, ":"))
					c.terminated = false
					if !isPtr {
						g.dropRef(obj)
					}
					r := c.temp()
					c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", slot))
					return r, resT
				}
				td := sym.Field.Owner
				if td == nil {
					td = g.typeDefOfType(ot)
				}
				off := g.fieldOffset(td, sym.Field)
				fp := c.temp()
				c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
				ft := g.subst(sym.Field.Type)
				v := g.loadFromAddr(fp, ft)
				if !isPtr {
					g.dropRef(obj)
				}
				return v, ft
			}
		case checker.SymFunc, checker.SymMethod:
			// Method value reference.
			if sym.Method != nil {
				if sym.Static {
					return g.makeClosure(sym.Method, false, "", nil), resT
				}
				obj, ot := g.expr(x.X)
				cl := g.makeClosure(sym.Method, true, obj, ot)
				g.dropRef(obj)
				return cl, resT
			}
		}
	}
	// Builtin property accesses (length / size as property? spec uses methods; support both).
	xt := g.typeOf(x.X)
	if xt != nil {
		switch xt.Kind {
		case types.KindString:
			if x.Name == "length" || x.Name == "byte_length" {
				sv, _ := g.expr(x.X)
				r := c.temp()
				if x.Name == "length" {
					c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_len(ptr ", sv, ")"))
				} else {
					c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_byte_len(ptr ", sv, ")"))
				}
				g.dropRef(sv)
				return r, types.I32
			}
		case types.KindVector, types.KindMap, types.KindSet:
			if x.Name == "length" || x.Name == "size" {
				sv, _ := g.expr(x.X)
				r := c.temp()
				switch xt.Kind {
				case types.KindVector:
					c.emit(xm.StringCat("  ", r, " = call i64 @xm_vec_size(ptr ", sv, ")"))
				case types.KindMap:
					c.emit(xm.StringCat("  ", r, " = call i64 @xm_map_size(ptr ", sv, ")"))
				case types.KindSet:
					c.emit(xm.StringCat("  ", r, " = call i64 @xm_set_size(ptr ", sv, ")"))
				}
				g.dropRef(sv)
				return r, types.I32
			}
		case types.KindArray:
			if x.Name == "length" || x.Name == "size" {
				sv, _ := g.expr(x.X)
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call i64 @xm_array_len(ptr ", sv, ")"))
				g.dropRef(sv)
				return r, types.I32
			}
		}
	}
	// Fallback: evaluate receiver and try field access by name at runtime layout.
	if x.X != nil {
		obj, ot := g.expr(x.X)
		if ot != nil && ot.Kind == types.KindOptional && ot.Elem != nil {
			inner, eT := g.unwrapOptionalOwned(obj, ot)
			obj = inner
			ot = eT
		}
		if td := g.typeDefOfType(ot); td != nil {
			off := g.fieldOffsetByName(td, x.Name)
			fp := c.temp()
			c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
			v := g.loadFromAddr(fp, resT)
			g.dropRef(obj)
			return v, resT
		}
		g.dropRef(obj)
	}
	return "null", resT
}

func (g *gen) emitMemberRef(x *ast.MemberRefExpr) (string, *types.Type) {
	c := g.curFn
	obj, objT := g.expr(x.X)
	ref, _ := g.expr(x.Ref)
	// Bind the receiver object into the unbound member-function closure:
	// fn already points to the method thunk; allocate an env slot holding obj.
	fn := c.temp()
	c.emit(xm.StringCat("  ", fn, " = call ptr @xm_closure_fn(ptr ", ref, ")"))
	env := c.temp()
	c.emit(xm.StringCat("  ", env, " = call ptr @xm_env_alloc(i64 8)"))
	if isRefType(objT) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", obj, ")"))
	}
	c.emit(xm.StringCat("  store ptr ", obj, ", ptr ", env))
	bound := c.temp()
	c.emit(xm.StringCat("  ", bound, " = call ptr @xm_closure_new(ptr ", fn, ", ptr ", env, ", ptr null)"))
	g.dropRef(ref)
	g.dropTmp(obj, objT)
	return bound, g.typeOf(x)
}

// ---------------------------------------------------------------------------
// Indexing
// ---------------------------------------------------------------------------

func (g *gen) emitIndex(x *ast.IndexExpr) (string, *types.Type) {
	c := g.curFn
	xt := g.typeOf(x.X)
	base, bt := g.expr(x.X)
	if bt != nil && bt.Kind == types.KindPointer && bt.Elem != nil {
		bt = bt.Elem
	}
	idx, idxT := g.expr(x.Index)
	switch {
	case bt != nil && bt.Kind == types.KindString:
		ci := g.toI64(idx, idxT)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_char_at(ptr ", base, ", i64 ", ci, ")"))
		g.dropRef(base)
		lt := g.llType(g.typeOf(x))
		if lt == "i64" {
			return r, types.Char
		}
		tr := c.temp()
		c.emit(xm.StringCat("  ", tr, " = trunc i64 ", r, " to ", lt))
		return tr, types.Char
	case bt != nil && bt.Kind == types.KindArray:
		ci := g.toI64(idx, idxT)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", base, ", i64 ", ci, ")"))
		v := g.loadFromAddr(p, bt.Elem)
		g.dropRef(base)
		return v, bt.Elem
	case bt != nil && bt.Kind == types.KindVector:
		ci := g.toI64(idx, idxT)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", base, ", i64 ", ci, ")"))
		v := g.loadFromAddr(p, bt.Elem)
		g.dropRef(base)
		return v, bt.Elem
	case bt != nil && bt.Kind == types.KindMap:
		key := g.asKeyValue(x.Index, idx, bt.Key)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_map_get_ptr(ptr ", base, ", ptr ", key, ")"))
		// Treat missing key as crash-equivalent: load via runtime get if absent.
		// Use a null-check to raise fatal instead of segfault.
		isNull := c.temp()
		c.emit(xm.StringCat("  ", isNull, " = icmp eq ptr ", p, ", null"))
		missL := c.label("map_missing")
		okL := c.label("map_ok")
		c.emit(xm.StringCat("  br i1 ", isNull, ", label %", missL, ", label %", okL))
		c.emit(xm.StringCat(missL, ":"))
		c.emit(xm.StringCat("  call void @xm_fatal(ptr ", g.stringGlobal("map key not found"), ")"))
		c.emit("  unreachable")
		c.emit(xm.StringCat(okL, ":"))
		c.terminated = false
		v := g.loadFromAddr(p, bt.Val)
		g.dropRef(base)
		return v, bt.Val
	case bt != nil && bt.Kind == types.KindUnknown:
		// Unknown container: assume vector<unknown>.
		ci := g.toI64(idx, idxT)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", base, ", i64 ", ci, ")"))
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", p))
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
		g.dropRef(base)
		return v, types.Unknown
	}
	// dangling pointer fallback
	_ = xt
	g.dropRef(base)
	return "null", g.typeOf(x)
}

func (g *gen) asKeyValue(e ast.Expr, val string, keyT *types.Type) string {
	c := g.curFn
	if keyT == nil {
		return val
	}
	switch keyT.Kind {
	case types.KindString, types.KindDecimal:
		// Runtime key_cmp for reference key kinds reads a pointer slot, so the
		// lookup/insert key must be the address of a slot holding the pointer.
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", val, ", ptr ", slot))
		return slot
	case types.KindBool:
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = zext i1 ", val, " to i64"))
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca i64"))
		c.emit(xm.StringCat("  store i64 ", r, ", ptr ", slot))
		return slot
	case types.KindF64:
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca double"))
		c.emit(xm.StringCat("  store double ", val, ", ptr ", slot))
		return slot
	}
	// Integers: promote to i64 slot.
	v64 := g.toI64(val, keyT)
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca i64"))
	c.emit(xm.StringCat("  store i64 ", v64, ", ptr ", slot))
	return slot
}

// ---------------------------------------------------------------------------
// Init lists (containers, struct literals)
// ---------------------------------------------------------------------------

func (g *gen) emitInitList(x *ast.InitListExpr, hint *types.Type) (string, *types.Type) {
	c := g.curFn
	t := g.typeOf(x)
	if td := g.info.InitStructs[x]; td != nil {
		// Struct/class struct literal without constructor.
		return g.emitStructLiteral(x, td)
	}
	target := t
	if target == nil || target.Kind == types.KindUnknown {
		target = g.info.InitTypes[x]
	}
	if target == nil {
		target = hint
	}
	if target == nil {
		// Infer vector<unknown> from numeric elements.
		et := types.Unknown
		if len(x.Elems) > 0 {
			et = g.typeOf(x.Elems[0].Value)
		}
		target = types.Vector(et)
	}
	switch target.Kind {
	case types.KindTuple:
		return g.emitTupleLiteral(x, target)
	case types.KindVector, types.KindSet, types.KindArray:
		return g.emitSeqLiteral(x, target)
	case types.KindMap:
		return g.emitMapLiteral(x, target)
	case types.KindOptional:
		if len(x.Elems) == 0 {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_opt_new(i64 8, i64 1, ptr null)"))
			return r, target
		}
		v, vt := g.expr(x.Elems[0].Value)
		v = g.convert(v, vt, target.Elem, x.Elems[0].Value)
		return g.wrapOptional(v, target.Elem, target), target
	case types.KindStruct, types.KindClass:
		if td := g.typeDefOfType(target); td != nil {
			return g.emitStructLiteralHint(x, td)
		}
	}
	// Unknown container target: vector of element types.
	et := types.Unknown
	if len(x.Elems) > 0 {
		et = g.typeOf(x.Elems[0].Value)
	}
	return g.emitSeqLiteral(x, types.Vector(et))
}

// emitTupleLiteral builds a multi-return tuple in the boxed-vector form used
// by retStmt and destructureStmt: an xm_vec with elem_size 8 and elem_ref 1
// holding an XmBox* per element.
func (g *gen) emitTupleLiteral(x *ast.InitListExpr, target *types.Type) (string, *types.Type) {
	c := g.curFn
	vec := c.temp()
	c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 1)"))
	for i, el := range x.Elems {
		var et *types.Type
		if i < len(target.TupleElems) {
			et = target.TupleElems[i]
		}
		v, vt := g.expr(el.Value)
		if et != nil && et.Kind != types.KindUnknown {
			v = g.convert(v, vt, et, el.Value)
			vt = et
		}
		box := g.boxValue(v, vt)
		if isRefType(vt) {
			g.dropRef(v)
		}
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", box, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
		g.dropRef(box)
	}
	return vec, target
}

func (g *gen) emitSeqLiteral(x *ast.InitListExpr, target *types.Type) (string, *types.Type) {
	c := g.curFn
	elemT := target.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	var container string
	switch target.Kind {
	case types.KindArray:
		n := int64(target.ArrayLen)
		if n == 0 {
			n = int64(len(x.Elems))
		}
		container = c.temp()
		c.emit(xm.StringCat("  ", container, " = call ptr @xm_array_new(i64 ", xm.I(n), ", i64 ", xm.I(elemSizeOf(elemT)), ", i64 ", xm.I(boolInt(isRefType(elemT))), ")"))
		c.emit(xm.StringCat("  call void @xm_array_set_tid(ptr ", container, ", i64 ", xm.I(runtimeTypeID(elemT)), ")"))
		for i, el := range x.Elems {
			v, vt := g.expr(el.Value)
			v = g.convert(v, vt, elemT, el.Value)
			g.storeElement(container, types.KindArray, elemT, int64(i), v, el.Value)
		}
		return container, target
	default:
		container = c.temp()
		c.emit(xm.StringCat("  ", container, " = call ptr @xm_vec_new(i64 ", xm.I(elemSizeOf(elemT)), ", i64 ", xm.I(boolInt(isRefType(elemT))), ")"))
		c.emit(xm.StringCat("  call void @xm_vec_set_tid(ptr ", container, ", i64 ", xm.I(runtimeTypeID(elemT)), ")"))
		for _, el := range x.Elems {
			if el.Spread {
				g.spreadIntoSeq(container, types.KindVector, elemT, el.Value)
				continue
			}
			v, vt := g.expr(el.Value)
			v = g.convert(v, vt, elemT, el.Value)
			g.pushInto(container, elemT, v, el.Value)
		}
		if target.Kind == types.KindSet {
			// Sets are stored in a runtime set; convert vector into set for API parity.
			sc := c.temp()
			c.emit(xm.StringCat("  ", sc, " = call ptr @xm_set_new(i64 ", xm.I(keySlotSize(elemT)), ", i64 ", xm.I(boolInt(isRefType(elemT))), ", i64 ", xm.I(g.keyKind(elemT)), ")"))
			// Copy elements from the temporary vector into the set.
			loopL := c.label("set_init_loop")
			endL := c.label("set_init_end")
			idxSlot := g.allocI64(c, 0)
			lenv := c.temp()
			c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_vec_size(ptr ", container, ")"))
			c.emit(xm.StringCat("  br label %", loopL))
			c.emit(xm.StringCat(loopL, ":"))
			c.terminated = false
			iv := c.temp()
			c.emit(xm.StringCat("  ", iv, " = load i64, ptr ", idxSlot))
			cmp := c.temp()
			c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", iv, ", ", lenv))
			bodyL := c.label("set_init_body")
			c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
			c.emit(xm.StringCat(bodyL, ":"))
			c.terminated = false
			p := c.temp()
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", container, ", i64 ", iv, ")"))
			kp := g.storeRuntimeAs(p, elemT)
			c.emit(xm.StringCat("  call void @xm_set_insert(ptr ", sc, ", ptr ", kp, ")"))
			nx := c.temp()
			c.emit(xm.StringCat("  ", nx, " = add i64 ", iv, ", 1"))
			c.emit(xm.StringCat("  store i64 ", nx, ", ptr ", idxSlot))
			c.emit(xm.StringCat("  br label %", loopL))
			c.emit(xm.StringCat(endL, ":"))
			c.terminated = false
			c.emit(xm.StringCat("  call void @xm_release(ptr ", container, ")"))
			return sc, target
		}
		return container, target
	}
}

func elemSizeOf(t *types.Type) int64 {
	if t == nil {
		return 8
	}
	switch t.Kind {
	case types.KindBool, types.KindByte:
		return 1
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		switch t.IntBits() {
		case 8:
			return 1
		case 16:
			return 2
		case 32:
			return 4
		}
		return 8
	}
	return 8
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (g *gen) pushInto(container string, elemT *types.Type, v string, node ast.Expr) {
	c := g.curFn
	if elemT == nil || elemT.Kind == types.KindUnknown || isRefType(elemT) {
		// xm_vec_push takes the address of the element slot, not the pointer.
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", container, ", ptr ", slot, ")"))
		// container retained; drop our temporary.
		g.dropTmp(v, elemT)
		return
	}
	lt := g.llType(elemT)
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
	c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
	c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", container, ", ptr ", slot, ")"))
}

func (g *gen) storeElement(container string, kind types.Kind, elemT *types.Type, idx int64, v string, node ast.Expr) {
	c := g.curFn
	if kind == types.KindArray {
		if isRefType(elemT) || elemT == nil || elemT.Kind == types.KindUnknown {
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
			c.emit(xm.StringCat("  call void @xm_array_set(ptr ", container, ", i64 ", xm.I(idx), ", ptr ", slot, ")"))
			if isRefType(elemT) {
				c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
			}
			return
		}
		lt := g.llType(elemT)
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
		c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_array_set(ptr ", container, ", i64 ", xm.I(idx), ", ptr ", slot, ")"))
	}
}

func (g *gen) emitMapLiteral(x *ast.InitListExpr, target *types.Type) (string, *types.Type) {
	c := g.curFn
	keyT, valT := target.Key, target.Val
	if keyT == nil {
		keyT = types.Unknown
	}
	if valT == nil {
		valT = types.Unknown
	}
	m := c.temp()
	c.emit(xm.StringCat("  ", m, " = call ptr @xm_map_new(i64 ", xm.I(keySlotSize(keyT)), ", i64 ", xm.I(elemSizeOf(valT)), ", i64 ", xm.I(g.keyKind(keyT)), ", i64 ", xm.I(boolInt(isRefType(keyT))), ", i64 ", xm.I(boolInt(isRefType(valT))), ")"))
	for _, el := range x.Elems {
		var kExpr, vExpr ast.Expr
		if pair, ok := el.Value.(*ast.InitListExpr); ok && len(pair.Elems) >= 2 {
			kExpr = pair.Elems[0].Value
			vExpr = pair.Elems[1].Value
		} else {
			// Single element init-list map<k,v> literal element could be CallExpr tuple; skip.
			continue
		}
		kv, kt := g.expr(kExpr)
		vv, vt := g.expr(vExpr)
		kv = g.convert(kv, kt, keyT, kExpr)
		vv = g.convert(vv, vt, valT, vExpr)
		var kptr string
		if isRefType(keyT) {
			kslot := c.temp()
			c.emit(xm.StringCat("  ", kslot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", kv, ", ptr ", kslot))
			kptr = kslot
		} else {
			kptr = g.asKeyValue(kExpr, kv, keyT)
		}
		var vptr string
		if isRefType(valT) {
			vslot := c.temp()
			c.emit(xm.StringCat("  ", vslot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", vv, ", ptr ", vslot))
			vptr = vslot
		} else {
			vslot := c.temp()
			lt := g.llType(valT)
			c.emit(xm.StringCat("  ", vslot, " = alloca ", lt))
			c.emit(xm.StringCat("  store ", lt, " ", vv, ", ptr ", vslot))
			vptr = vslot
		}
		c.emit(xm.StringCat("  call void @xm_map_insert(ptr ", m, ", ptr ", kptr, ", ptr ", vptr, ")"))
		g.dropTmp(kv, kt)
		g.dropTmp(vv, vt)
	}
	return m, target
}

func keySlotSize(t *types.Type) int64 {
	if t == nil {
		return 8
	}
	switch t.Kind {
	case types.KindF64:
		return 8
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum, types.KindBool, types.KindByte:
		return 8 // key_cmp in runtime always reads 8 bytes (int64/uint64)
	}
	return 8
}

func (g *gen) emitStructLiteral(x *ast.InitListExpr, td *checker.TypeDef) (string, *types.Type) {
	return g.emitStructLiteralHint(x, td)
}

func (g *gen) emitStructLiteralHint(x *ast.InitListExpr, td *checker.TypeDef) (string, *types.Type) {
	c := g.curFn
	if td == nil {
		return "null", types.Unknown
	}
	if td.Kind == "class" {
		// Class literal: invoke the matching constructor if one exists.
		if fn := g.findDefaultCtor(td, len(x.Elems)); fn != nil {
			obj := c.temp()
			c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
			parts := []string{"ptr " + obj}
			var drops []*types.Type
			var dropVals []string
			for i, el := range x.Elems {
				var pt *types.Type
				if i < len(fn.Params) {
					pt = fn.Params[i].Type
				}
				v, vt := g.expr(el.Value)
				lt := "ptr"
				if pt != nil {
					v = g.convert(v, vt, pt, el.Value)
					lt = g.llType(pt)
					if lt == "void" {
						lt = "ptr"
					}
				} else {
					lt = g.llType(vt)
					if lt == "void" {
						lt = "ptr"
					}
				}
				parts = append(parts, xm.StringCat(lt, " ", v))
				drops = append(drops, pt)
				dropVals = append(dropVals, v)
			}
			c.emit(xm.StringCat("  call void @", g.funcName(fn), "(", strings.Join(parts, ", "), ")"))
			for i, dv := range dropVals {
				if drops[i] != nil && isRefType(drops[i]) {
					g.dropRef(dv)
				}
			}
			return obj, td.Sem
		}
	}
	obj := c.temp()
	c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
	// Default field initializers run first; positional values overwrite them.
	g.emitFieldDefaults(td, obj)
	for i, el := range x.Elems {
		if i >= len(td.AllFields) {
			break
		}
		f := td.AllFields[i]
		v, vt := g.expr(el.Value)
		v = g.convert(v, vt, f.Type, el.Value)
		off := g.fieldOffset(td, f)
		fp := c.temp()
		c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
		ft := g.llFieldType(f.Type)
		c.emit(xm.StringCat("  store ", ft, " ", v, ", ptr ", fp))
		if isRefType(f.Type) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
			c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
		}
	}
	g.emitInitBlocks(td, obj)
	return obj, td.Sem
}

func (g *gen) findDefaultCtor(td *checker.TypeDef, nargs int) *checker.FuncInfo {
	for _, ctor := range td.Ctors {
		fixed := len(ctor.Params)
		if ctor.Variadic {
			fixed--
		}
		if ctor.Variadic && nargs >= fixed {
			return ctor
		}
		if fixed == nargs {
			return ctor
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Closures / lambdas
// ---------------------------------------------------------------------------

func (g *gen) makeClosure(fn *checker.FuncInfo, member bool, recv string, recvT *types.Type) string {
	c := g.curFn
	name := g.funcName(fn)
	if !member {
		// plain function pointer wrapped in closure with null env
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", name, ", ptr null, ptr null)"))
		return r
	}
	// Bound method: store receiver in a heap env slot (8 bytes).
	env := c.temp()
	c.emit(xm.StringCat("  ", env, " = call ptr @xm_env_alloc(i64 8)"))
	if isRefType(recvT) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", recv, ")"))
	}
	c.emit(xm.StringCat("  store ptr ", recv, ", ptr ", env))
	// The closure will call a thunk generated for member method taking receiver from env.
	thunk := g.methodThunk(fn)
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", thunk, ", ptr ", env, ", ptr null)"))
	return r
}

func (g *gen) methodThunk(fn *checker.FuncInfo) string {
	key := xm.StringCat("thunk_", g.sanitize(g.funcName(fn)))
	if g.thunks[key] {
		return key
	}
	g.thunks[key] = true
	// Build a small wrapper: ptr fn(ptr closure, args...) -> calls receiver with args.
	var b strings.Builder
	target := g.funcName(fn)
	// Determine arity from fn params and types.
	var pdecls []string
	pdecls = append(pdecls, "ptr %cl")
	var ptys []string
	ptys = append(ptys, "ptr")
	callArgs := []string{}
	callArgs = append(callArgs, "ptr %recv")
	idx := 1
	for _, p := range fn.Params {
		lt := g.llType(p.Type)
		if lt == "void" {
			lt = "ptr"
		}
		pdecls = append(pdecls, xm.StringCat(lt, " %a", xm.I(idx-1)))
		ptys = append(ptys, lt)
		callArgs = append(callArgs, xm.StringCat(lt, " %a", xm.I(idx-1)))
		idx++
	}
	retLL := g.llType(fn.Result)
	if fn.Result == nil {
		retLL = "void"
	}
	_ = ptys
	b.WriteString(xm.StringCat("define internal ", retLL, " @", key, "(", strings.Join(pdecls, ", "), ") {\n"))
	b.WriteString("entry:\n")
	// `%cl` is the closure environment passed by callClosure; slot 0 holds the receiver.
	b.WriteString("  %recv = load ptr, ptr %cl\n")
	if retLL == "void" {
		b.WriteString(xm.StringCat("  call void @", target, "(", strings.Join(callArgs, ", "), ")\n"))
		b.WriteString("  ret void\n")
	} else {
		b.WriteString(xm.StringCat("  %res = call ", retLL, " @", target, "(", strings.Join(callArgs, ", "), ")\n"))
		b.WriteString(xm.StringCat("  ret ", retLL, " %res\n"))
	}
	b.WriteString("}\n")
	g.bodies = append(g.bodies, b.String())
	return key
}

func (g *gen) emitLambdaValue(x *ast.LambdaExpr) (string, *types.Type) {
	c := g.curFn
	name := g.lambdaFn[x]
	if name == "" {
		return "null", g.typeOf(x)
	}
	li := g.info.Lambdas[x]
	var env string
	if li != nil && len(li.Captures) > 0 {
		env = c.temp()
		c.emit(xm.StringCat("  ", env, " = call ptr @xm_env_alloc(i64 ", xm.I(len(li.Captures)*8), ")"))
		for i, cap := range li.Captures {
			var val string
			var vt *types.Type
			if cap.This {
				val = g.thisObj()
				vt = cap.Type
			} else if cap.Var != nil {
				if sl := g.lookupVar(cap.Var); sl != nil {
					val = g.loadVar(sl)
					vt = sl.t
				} else if g.lookupSlot(cap.Name) != nil {
					sl := g.lookupSlot(cap.Name)
					val = g.loadVar(sl)
					vt = sl.t
				} else if cap.Var.Global || cap.Var.Static {
					val, vt = g.loadGlobal(cap.Var)
				}
			} else if sl := g.lookupSlot(cap.Name); sl != nil {
				val = g.loadVar(sl)
				vt = sl.t
			}
			if val == "" {
				val = "null"
				if vt == nil || !isRefType(vt) {
					val = "0"
				}
			}
			slotPtr := c.temp()
			if refCap := isRefType(vt); refCap {
				c.emit(xm.StringCat("  ", slotPtr, " = alloca ptr"))
				c.emit(xm.StringCat("  store ptr ", val, ", ptr ", slotPtr))
				c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
				c.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
			} else {
				raw := g.toI64(val, vt)
				c.emit(xm.StringCat("  ", slotPtr, " = alloca i64"))
				c.emit(xm.StringCat("  store i64 ", raw, ", ptr ", slotPtr))
			}
			// copy value into env slot
			ev := c.temp()
			c.emit(xm.StringCat("  ", ev, " = getelementptr i8, ptr ", env, ", i64 ", xm.I(i*8)))
			if isRefType(vt) {
				v := c.temp()
				c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", slotPtr))
				c.emit(xm.StringCat("  store ptr ", v, ", ptr ", ev))
			} else {
				v := c.temp()
				c.emit(xm.StringCat("  ", v, " = load i64, ptr ", slotPtr))
				c.emit(xm.StringCat("  store i64 ", v, ", ptr ", ev))
			}
		}
	}
	r := c.temp()
	if env == "" {
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", name, ", ptr null, ptr null)"))
	} else {
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_closure_new(ptr @", name, ", ptr ", env, ", ptr null)"))
	}
	return r, g.typeOf(x)
}

func (g *gen) emitReflect(x *ast.ReflectExpr) (string, *types.Type) {
	c := g.curFn
	if x.IsType && x.Type != nil {
		t := g.info.Types[x]
		if t == nil || t.Kind == types.KindUnknown {
			if x.Type != nil {
				t = types.Unknown
			}
		}
		// Resolve the reflected type from the type node when the checker stored unknown.
		resolved := g.typeOf(x)
		_ = resolved
		rt := g.info.ReflectTypes[x]
		if rt == nil {
			rt = g.resolveReflectType(x)
		}
		rt = g.subst(rt)
		if rt != nil && rt.Kind == types.KindUnknown && rt.Name != "" {
			key := rt.Name
			if len(key) > 0 && key[0] == '#' {
				key = key[1:]
			}
			if g.curSubst != nil {
				if sub, ok := g.curSubst[key]; ok {
					rt = sub
				}
			}
		}
		tid := runtimeTypeID(rt)
		nm := "unknown"
		if rt != nil {
			nm = rt.String()
			if td := g.typeDefOfType(rt); td != nil {
				nm = td.Name
			}
		}
		name := g.stringGlobal(nm)
		obj := c.temp()
		c.emit(xm.StringCat("  ", obj, " = call ptr @xm_reflect_type(i64 ", xm.I(tid), ", ptr ", name, ")"))
		boxed := g.boxValue(obj, types.Unknown)
		// boxValue(unknown) returns the value as-is; wrap the TypeInfo object.
		if boxed == obj {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_ref(i64 18, ptr ", obj, ")"))
			return r, types.Unknown
		}
		return boxed, types.Unknown
	}
	v, vt := g.expr(x.X)
	box := g.boxValue(v, vt)
	name := "null"
	if id, ok := x.X.(*ast.Ident); ok {
		if sym := g.info.Idents[id]; sym != nil && sym.Var != nil && sym.Var.Const {
			name = g.stringGlobal(id.Name)
		}
	}
	obj := c.temp()
	c.emit(xm.StringCat("  ", obj, " = call ptr @xm_reflect_value(ptr ", box, ", ptr ", name, ")"))
	if box != v {
		g.dropRef(box)
	} else {
		g.dropTmp(v, vt)
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_ref(i64 18, ptr ", obj, ")"))
	return r, types.Unknown
}

func (g *gen) resolveReflectType(x *ast.ReflectExpr) *types.Type {
	if x == nil || x.Type == nil {
		return types.Unknown
	}
	if t := g.info.Types[x]; t != nil && t.Kind != types.KindUnknown {
		return t
	}
	// Fall back to a name-based builtin/user type.
	if x.Type.Name != "" {
		if bt := types.Builtin(x.Type.Name); bt != nil && len(x.Type.Args) == 0 {
			return bt
		}
		for _, td := range g.info.Classes {
			if td != nil && td.Name == x.Type.Name {
				return td.Sem
			}
		}
	}
	return types.Unknown
}

// ---------------------------------------------------------------------------
// Calls
// ---------------------------------------------------------------------------

func (g *gen) emitCall(x *ast.CallExpr) (string, *types.Type) {
	ci := g.info.Calls[x]
	resT := g.typeOf(x)
	if ci == nil {
		// Fallback: call function value.
		callee, ct := g.expr(x.Fun)
		return g.callClosure(callee, ct, x, resT, 0)
	}
	if ci.OptionalChain {
		return g.emitOptionalCall(x, ci, resT)
	}
	switch ci.Kind {
	case checker.CallMethod:
		return g.emitMethodCall(x, ci, resT)
	case checker.CallStatic:
		return g.emitStaticCall(x, ci, resT)
	case checker.CallCtor:
		return g.emitCtorCall(x, ci, resT)
	case checker.CallFree:
		return g.emitFreeCall(x, ci, resT)
	case checker.CallConvert:
		return g.emitConvertCall(x, ci, resT)
	case checker.CallBuiltin:
		return g.emitBuiltinCall(x, ci, resT)
	case checker.CallFuncValue:
		return g.emitFuncValueCall(x, ci, resT)
	default:
		return g.emitDynamicCall(x, ci, resT)
	}
}

func (g *gen) emitFreeCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	fn := ci.Func
	if fn == nil {
		return "null", resT
	}
	if fn.Builtin != "" {
		return g.emitBuiltinFunc(x, fn.Builtin, resT)
	}
	if fn.Decl != nil && fn.Decl.Name == "sizeof" && len(x.Args) == 1 {
		t := g.typeOf(x.Args[0].Value)
		return xm.I(typeSize(t)), types.U128
	}
	if fn.Decl != nil && fn.Decl.Extern {
		return g.emitExternCall(x, fn, resT)
	}
	if fn.Variadic {
		// Fixed params first, then a vector<unknown> for variadic args.
		fixed := len(fn.Params) - 1
		var vals []string
		var fixedDrops []string
		var fixedTypes []*types.Type
		for i := 0; i < fixed && i < len(x.Args); i++ {
			v, vt := g.expr(x.Args[i].Value)
			pt := fn.Params[i].Type
			v = g.convert(v, vt, pt, x.Args[i].Value)
			vals = append(vals, v)
			fixedDrops = append(fixedDrops, v)
			fixedTypes = append(fixedTypes, pt)
		}
		vec := g.buildVariadic(x.Args[fixed:])
		vals = append(vals, vec)
		ret := g.callDirect(fn, vals, resT)
		g.dropRef(vec)
		for i, v := range fixedDrops {
			g.dropTmp(v, fixedTypes[i])
		}
		return ret, resultTypeOf(fn, resT)
	}
	return g.callChecked(x, fn, resT)
}

func (g *gen) callChecked(x *ast.CallExpr, fn *checker.FuncInfo, resT *types.Type) (string, *types.Type) {
	fn = g.resolveFunc(fn)
	resT = g.subst(resT)
	var vals []string
	for i, a := range x.Args {
		v, vt := g.expr(a.Value)
		if i < len(fn.Params) {
			pt := g.subst(fn.Params[i].Type)
			if pt != nil && pt.Kind == types.KindOptional && a.Spread {
				// spread into optional param unsupported
			}
			v = g.convert(v, vt, pt, a.Value)
			if pt != nil && isRefType(pt) {
				// convert returns owned ref for refs; call consumes it via borrow.
			}
		}
		vals = append(vals, v)
	}
	if fn.Decl != nil && !fn.Variadic {
		for i := len(vals); i < len(fn.Params); i++ {
			pt := fn.Params[i].Type
			var v string
			var vt *types.Type
			if i < len(fn.Decl.Params) && fn.Decl.Params[i].Default != nil {
				v, vt = g.expr(fn.Decl.Params[i].Default)
			} else {
				lt := g.llType(pt)
				if lt == "void" {
					lt = "ptr"
				}
				v = zeroLL(lt)
				vt = pt
			}
			v = g.convert(v, vt, pt, x)
			vals = append(vals, v)
		}
	}
	res := g.callDirect(fn, vals, resT)
	// Release arg temps (owned).
	for i, v := range vals {
		var pt *types.Type
		if i < len(fn.Params) {
			pt = fn.Params[i].Type
		}
		g.dropTmp(v, pt)
	}
	return res, resultTypeOf(fn, resT)
}

func (g *gen) callDirect(fn *checker.FuncInfo, args []string, resT *types.Type) string {
	c := g.curFn
	name := g.funcName(fn)
	argTypes := g.funcArgTypes(fn)
	typed := make([]string, 0, len(args))
	for i, a := range args {
		lt := "ptr"
		if i < len(argTypes) {
			lt = argTypes[i]
		}
		typed = append(typed, xm.StringCat(lt, " ", a))
	}
	retLL := "void"
	rt := fn.Result
	if rt != nil {
		retLL = g.llType(rt)
	}
	if resT != nil {
		retLL = g.llType(resT)
	}
	if retLL == "void" {
		c.emit(xm.StringCat("  call void @", name, "(", strings.Join(typed, ", "), ")"))
		return ""
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ", retLL, " @", name, "(", strings.Join(typed, ", "), ")"))
	return r
}

// funcArgTypes returns the LLVM type strings for a function's parameters in
// call order (receiver first for non-static methods, variadic tail as ptr).
func (g *gen) funcArgTypes(fn *checker.FuncInfo) []string {
	if fn == nil {
		return nil
	}
	if ts, ok := g.argTypes[fn]; ok {
		return ts
	}
	var out []string
	if fn.Receiver != nil && !fn.IsStatic {
		out = append(out, "ptr")
	}
	for _, p := range fn.Params {
		lt := g.llType(p.Type)
		if p.Variadic {
			lt = "ptr"
		}
		if lt == "void" {
			lt = "ptr"
		}
		out = append(out, lt)
	}
	g.argTypes[fn] = out
	return out
}

func resultTypeOf(fn *checker.FuncInfo, resT *types.Type) *types.Type {
	if resT != nil {
		return resT
	}
	if fn != nil && fn.Result != nil {
		return fn.Result
	}
	return types.Void
}

func (g *gen) emitExternCall(x *ast.CallExpr, fn *checker.FuncInfo, resT *types.Type) (string, *types.Type) {
	// Treat as direct C call to runtime symbol.
	var vals []string
	for i, a := range x.Args {
		v, vt := g.expr(a.Value)
		var pt *types.Type
		if i < len(fn.Params) {
			pt = fn.Params[i].Type
			v = g.convert(v, vt, pt, a.Value)
		} else {
			pt = vt
		}
		vals = append(vals, v)
		_ = pt
	}
	ret := g.callDirect(fn, vals, resT)
	for i, v := range vals {
		var pt *types.Type
		if i < len(fn.Params) {
			pt = fn.Params[i].Type
		}
		g.dropTmp(v, pt)
	}
	return ret, resultTypeOf(fn, resT)
}

func (g *gen) emitMethodCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	m := ci.Method
	if m == nil {
		m = ci.Func
	}
	var recv string
	var recvT *types.Type
	if g.chainSet {
		recv = g.chainRecv
		recvT = g.chainRecvT
		g.chainSet = false
	} else if ci.RecvExpr != nil {
		recv, recvT = g.expr(ci.RecvExpr)
	} else if ci.RecvType != nil {
		// Implicit this call.
		recv = g.thisObj()
		recvT = ci.RecvType
	} else if me, ok := x.Fun.(*ast.MemberExpr); ok {
		recv, recvT = g.expr(me.X)
	}
	if recvT != nil && recvT.Kind == types.KindOptional && recvT.Elem != nil && m != nil && m.Receiver == nil {
		// optional builtin
	} else if recvT != nil && recvT.Kind == types.KindOptional && recvT.Elem != nil {
		inner, eT := g.unwrapOptionalOwned(recv, recvT)
		recv = inner
		recvT = eT
	}
	if recvT != nil && recvT.Kind == types.KindPointer && recvT.Elem != nil {
		recvT = recvT.Elem
	}
	recvWasPtr := false
	isThisRecv := ci.RecvExpr == nil && ci.RecvType != nil
	if ci.RecvExpr != nil {
		if rt := g.typeOf(ci.RecvExpr); rt != nil && rt.Kind == types.KindPointer {
			recvWasPtr = true
		}
	} else if ci.RecvType != nil && ci.RecvType.Kind == types.KindPointer {
		recvWasPtr = true
	}
	if m == nil {
		// Dynamic method call on unknown receiver.
		if len(x.Args) == 0 {
			r := g.curFn.temp()
			g.curFn.emit(xm.StringCat("  ", r, " = call ptr @xm_obj_to_string(ptr ", recv, ")"))
			g.dropRef(recv)
			return r, types.String
		}
	}
	// Build arguments. If interface/base dispatch might apply, still call statically
	// when receiver's static type determines the method.
	var args []string
	var argDrops []string
	var argDropTypes []*types.Type
	argTypes := ci.Args
	argIdx := 0
	if recv != "" {
		args = append(args, recv)
		argDrops = append(argDrops, recv)
		if recvWasPtr || isThisRecv {
			// Pointer receivers are borrowed; implicit `this` is loaded
			// without retaining (thisObj), so it must never be released
			// here or singleton instances get freed prematurely.
			argDropTypes = append(argDropTypes, nil)
		} else {
			argDropTypes = append(argDropTypes, recvT)
		}
	}
	if m != nil && m.Variadic {
		fixed := len(m.Params) - 1
		for i := 0; i < fixed && i < len(x.Args); i++ {
			v, vt := g.expr(x.Args[i].Value)
			pt := m.Params[i].Type
			v = g.convert(v, vt, pt, x.Args[i].Value)
			args = append(args, v)
			argDrops = append(argDrops, v)
			argDropTypes = append(argDropTypes, pt)
			argIdx++
		}
		vec := g.buildVariadic(x.Args[argIdx:])
		args = append(args, vec)
		res := g.callMethodDirect(m, args, resT)
		g.dropRef(vec)
		for i, v := range argDrops {
			g.dropTmp(v, argDropTypes[i])
		}
		return res, resultTypeOf(m, resT)
	}
	if m != nil {
		if len(x.Args) != len(m.Params) && len(m.Params) > 0 {
			// Best effort: convert provided args by corresponding types.
		}
		for i, a := range x.Args {
			v, vt := g.expr(a.Value)
			var pt *types.Type
			if i < len(m.Params) {
				pt = m.Params[i].Type
				v = g.convert(v, vt, pt, a.Value)
			}
			args = append(args, v)
			argDrops = append(argDrops, v)
			argDropTypes = append(argDropTypes, pt)
		}
		// Default parameter values when fewer args passed.
		for i := len(x.Args); i < len(m.Params); i++ {
			pt := m.Params[i].Type
			args = append(args, zeroLL(g.llType(pt)))
		}
	} else {
		for _, a := range x.Args {
			v, vt := g.expr(a.Value)
			args = append(args, g.boxValue(v, vt))
			g.dropTmp(v, vt)
		}
	}
	_ = argTypes
	if m == nil {
		// Unknown receiver method: fall back to printing conversion.
		if recv != "" {
			g.dropRef(recv)
		}
		return "null", resT
	}
	res := g.callMethodDirect(m, args, resT)
	for i, v := range argDrops {
		g.dropTmp(v, argDropTypes[i])
	}
	return res, resultTypeOf(m, resT)
}

// callMethodDirect invokes a method function. For interface-typed receivers
// where concrete implementations may differ, a virtual dispatch lookup is used.
func (g *gen) callMethodDirect(m *checker.FuncInfo, args []string, resT *types.Type) string {
	c := g.curFn
	// Decide static vs virtual dispatch: if method is declared on an interface type
	// or receiver static type is an interface, use dynamic lookup.
	rt := resT
	if rt == nil || rt.Kind == types.KindUnknown {
		rt = m.Result
	}
	retLL := "void"
	if rt != nil {
		if rt.Kind != types.KindUnknown {
			retLL = g.llType(rt)
		} else if m.Result != nil {
			retLL = g.llType(m.Result)
		}
	}
	argTypes := g.funcArgTypes(m)
	typed := make([]string, 0, len(args))
	for i, a := range args {
		lt := "ptr"
		if i < len(argTypes) {
			lt = argTypes[i]
		}
		typed = append(typed, xm.StringCat(lt, " ", a))
	}
	// Method declared on interface or receiver abstract: virtual dispatch.
	if m.Receiver != nil && m.Receiver.Kind == "interface" && len(args) > 0 {
		recv := args[0]
		mid := c.temp()
		c.emit(xm.StringCat("  ", mid, " = call ptr @xm_lookup_method(ptr ", recv, ", i64 ", xm.I(m.MethodID), ")"))
		mp := c.temp()
		c.emit(xm.StringCat("  ", mp, " = icmp eq ptr ", mid, ", null"))
		missL := c.label("mmiss")
		okL := c.label("mok")
		c.emit(xm.StringCat("  br i1 ", mp, ", label %", missL, ", label %", okL))
		c.emit(xm.StringCat(missL, ":"))
		c.emit("  call void @xm_method_missing()")
		c.emit("  unreachable")
		c.emit(xm.StringCat(okL, ":"))
		c.terminated = false
		if retLL == "void" {
			c.emit(xm.StringCat("  call void ", mid, "(", strings.Join(typed, ", "), ")"))
			return ""
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ", fnPtrSig(m, retLL), " ", mid, "(", strings.Join(typed, ", "), ")"))
		return r
	}
	if retLL == "void" {
		c.emit(xm.StringCat("  call void @", g.funcName(m), "(", strings.Join(typed, ", "), ")"))
		return ""
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ", retLL, " @", g.funcName(m), "(", strings.Join(typed, ", "), ")"))
	return r
}

func fnPtrSig(m *checker.FuncInfo, retLL string) string {
	// Indirect call signature: ptr receiver, then typed args.
	parts := []string{"ptr"}
	for _, p := range m.Params {
		lt := "ptr"
		switch p.Type.Kind {
		case types.KindF64:
			lt = "double"
		case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
			switch p.Type.IntBits() {
			case 8:
				lt = "i8"
			case 16:
				lt = "i16"
			case 32:
				lt = "i32"
			default:
				lt = "i64"
			}
		case types.KindBool:
			lt = "i1"
		}
		parts = append(parts, lt)
	}
	// Our generated methods take ptr for bool? No: bool params are i1 in definitions.
	// Signature must match generated function exactly, so recompute matching llType.
	parts = []string{"ptr"}
	for _, p := range m.Params {
		parts = append(parts, llTypeStatic(p.Type))
	}
	return xm.StringCat(retLL, " (", strings.Join(parts, ", "), ")")
}

func llTypeStatic(t *types.Type) string {
	if t == nil {
		return "ptr"
	}
	switch t.Kind {
	case types.KindBool:
		return "i1"
	case types.KindF64:
		return "double"
	case types.KindChar:
		return "i32"
	case types.KindByte:
		return "i8"
	case types.KindInt, types.KindUint, types.KindEnum:
		switch t.IntBits() {
		case 8:
			return "i8"
		case 16:
			return "i16"
		case 32:
			return "i32"
		case 64:
			return "i64"
		}
		return "i32"
	}
	return "ptr"
}

func (g *gen) emitStaticCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	m := ci.Method
	if m == nil {
		m = ci.Func
	}
	if m == nil {
		return "null", resT
	}
	if m.Builtin != "" {
		return g.emitBuiltinFunc(x, m.Builtin, resT)
	}
	if m.Variadic {
		fixed := len(m.Params) - 1
		var args []string
		var fixedDrops []string
		var fixedTypes []*types.Type
		for i := 0; i < fixed && i < len(x.Args); i++ {
			v, vt := g.expr(x.Args[i].Value)
			pt := m.Params[i].Type
			v = g.convert(v, vt, pt, x.Args[i].Value)
			args = append(args, v)
			fixedDrops = append(fixedDrops, v)
			fixedTypes = append(fixedTypes, pt)
		}
		vec := g.buildVariadic(x.Args[fixed:])
		args = append(args, vec)
		res := g.callDirect(m, args, resT)
		g.dropRef(vec)
		for i, v := range fixedDrops {
			g.dropTmp(v, fixedTypes[i])
		}
		return res, resultTypeOf(m, resT)
	}
	var vals []string
	for i, a := range x.Args {
		v, vt := g.expr(a.Value)
		var pt *types.Type
		if i < len(m.Params) {
			pt = m.Params[i].Type
			v = g.convert(v, vt, pt, a.Value)
		}
		vals = append(vals, v)
	}
	res := g.callDirect(m, vals, resT)
	for i, v := range vals {
		var pt *types.Type
		if i < len(m.Params) {
			pt = m.Params[i].Type
		}
		g.dropTmp(v, pt)
	}
	return res, resultTypeOf(m, resT)
}

func (g *gen) emitCtorCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	td := ci.TypeDef
	if ci.Func == nil && ci.Method != nil {
		ci.Func = ci.Method
	}
	// Braced init list call form.
	if x.Init != nil {
		if td != nil && td.Kind == "class" {
			if ci.Func != nil {
				return g.emitCtorInvoke(x, ci.Func, td, ci, resT)
			}
			// implicit default ctor.
			return g.emitImplicitCtorCall(td, x, nil, nil, resT)
		}
		return g.emitInitList(x.Init, resT)
	}
	if ci.IsStructLit || ci.IsCtor == false && td != nil && td.Kind == "struct" && ci.Func == nil {
		// struct aggregate literal with args.
	}
	if td == nil {
		return "null", resT
	}
	if td.Kind == "struct" || (ci.Func == nil && td.Kind == "class") {
		if td.Kind == "struct" {
			if ci.Func != nil {
				return g.emitCtorInvoke(x, ci.Func, td, ci, resT)
			}
			// Struct call: positional fields.
			obj := c.temp()
			c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
			g.emitFieldDefaults(td, obj)
			for i, a := range x.Args {
				if i >= len(td.AllFields) {
					break
				}
				f := td.AllFields[i]
				v, vt := g.expr(a.Value)
				v = g.convert(v, vt, f.Type, a.Value)
				off := g.fieldOffset(td, f)
				fp := c.temp()
				c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
				ft := g.llFieldType(f.Type)
				if isRefType(f.Type) {
					c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
					c.emit(xm.StringCat("  store ptr ", v, ", ptr ", fp))
					c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
				} else {
					c.emit(xm.StringCat("  store ", ft, " ", v, ", ptr ", fp))
				}
			}
			g.emitInitBlocks(td, obj)
			return obj, td.Sem
		}
		// Class with no explicit constructors.
		if len(td.Ctors) == 0 {
			td = g.instantiatedTD(td, resT)
			if len(x.Args) > 0 {
				// aggregate-like init
				obj := c.temp()
				c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSymT(td, resT), ")"))
				g.emitFieldDefaults(td, obj)
				for i, a := range x.Args {
					if i >= len(td.AllFields) {
						break
					}
					f := td.AllFields[i]
					v, vt := g.expr(a.Value)
					v = g.convert(v, vt, f.Type, a.Value)
					off := g.fieldOffset(td, f)
					fp := c.temp()
					c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
					ft := g.llFieldType(f.Type)
					if isRefType(f.Type) {
						c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
						c.emit(xm.StringCat("  store ptr ", v, ", ptr ", fp))
						c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
					} else {
						c.emit(xm.StringCat("  store ", ft, " ", v, ", ptr ", fp))
					}
				}
				g.emitInitBlocks(td, obj)
				return obj, td.Sem
			}
			return g.emitImplicitCtorCall(td, x, nil, nil, resT)
		}
	}
	if ci.Func != nil {
		return g.emitCtorInvoke(x, ci.Func, td, ci, resT)
	}
	return g.emitImplicitCtorCall(td, x, nil, nil, resT)
}

func (g *gen) emitCtorInvoke(x *ast.CallExpr, ctor *checker.FuncInfo, td *checker.TypeDef, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	// Allocate the object here, then invoke constructor body with `this`.
	c := g.curFn
	td = g.instantiatedTD(td, resT)
	obj := c.temp()
	c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
	// If ctor body is nil (implicit), run field initializers inline.
	if ctor == nil || ctor.Decl == nil || ctor.Decl.Body == nil {
		// Handle implicit ctor: initialize fields from ctor signature defaults if any.
		g.emitFieldDefaults(td, obj)
		g.emitInitBlocks(td, obj)
		return obj, td.Sem
	}
	// Braced construction `Type{...}` stores its arguments in x.Init.Elems.
	args := x.Args
	if x.Init != nil && len(x.Init.Elems) > 0 {
		args = make([]ast.CallArg, 0, len(x.Init.Elems))
		for _, el := range x.Init.Elems {
			args = append(args, ast.CallArg{Value: el.Value})
		}
	}
	// Build args.
	parts := []string{"ptr " + obj}
	var dropVals []string
	var dropTypes []*types.Type
	for i, a := range args {
		v, vt := g.expr(a.Value)
		lt := g.llType(vt)
		var pt *types.Type
		if i < len(ctor.Params) {
			pt = ctor.Params[i].Type
			v = g.convert(v, vt, pt, a.Value)
			lt = g.llType(pt)
		}
		if lt == "void" {
			lt = "ptr"
		}
		parts = append(parts, xm.StringCat(lt, " ", v))
		dropVals = append(dropVals, v)
		dropTypes = append(dropTypes, pt)
	}
	// Default parameter values missing.
	for i := len(args); i < len(ctor.Params); i++ {
		pt := ctor.Params[i].Type
		lt := g.llType(pt)
		if lt == "void" {
			lt = "ptr"
		}
		parts = append(parts, xm.StringCat(lt, " ", zeroLL(lt)))
	}
	c.emit(xm.StringCat("  call void @", g.funcName(ctor), "(", strings.Join(parts, ", "), ")"))
	for i, v := range dropVals {
		if dt := dropTypes[i]; dt != nil && isRefType(dt) {
			g.dropRef(v)
		}
	}
	return obj, td.Sem
}

func (g *gen) emitImplicitCtorCall(td *checker.TypeDef, x *ast.CallExpr, _ any, _ any, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	td = g.instantiatedTD(td, resT)
	obj := c.temp()
	c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSymT(td, resT), ")"))
	g.emitFieldDefaults(td, obj)
	g.emitInitBlocks(td, obj)
	if resT != nil {
		return obj, resT
	}
	return obj, td.Sem
}

func (g *gen) emitFuncValueCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	var callee string
	var ct *types.Type
	if ci != nil && ci.FuncType != nil {
		ct = ci.FuncType
	}
	switch f := x.Fun.(type) {
	case *ast.LambdaExpr:
		callee, ct = g.expr(f)
	case *ast.Ident:
		// Direct local variable holding a closure.
		if id := g.info.Idents[f]; id != nil && id.Var != nil {
			if sl := g.lookupVar(id.Var); sl != nil {
				callee = g.loadVar(sl)
				ct = id.Var.Type
			} else if id.Var.Global || id.Var.Static {
				callee, ct = g.loadGlobal(id.Var)
			}
		}
		if callee == "" {
			if sl := g.lookupSlot(f.Name); sl != nil {
				callee = g.loadVar(sl)
				ct = sl.t
			}
		}
		if callee == "" {
			// Named function used as value.
			if sym := g.info.Idents[f]; sym != nil && sym.Func != nil {
				callee = g.makeClosure(sym.Func, false, "", nil)
			}
		}
	default:
		callee, ct = g.expr(x.Fun)
	}
	if callee == "" {
		// Try anonymous expression like call result.
		callee, ct = g.expr(x.Fun)
	}
	return g.callClosure(callee, ct, x, resT, 0)
}

func (g *gen) callClosure(callee string, ct *types.Type, x *ast.CallExpr, resT *types.Type, recvIndex int) (string, *types.Type) {
	c := g.curFn
	if callee == "" {
		return "null", resT
	}
	var paramTs []*types.Type
	if ct != nil {
		if ct.Kind == types.KindPointer && ct.Elem != nil {
			ct = ct.Elem
		}
		if ct.Kind == types.KindFunc {
			paramTs = ct.ParamTypes
		}
	}
	retT := resT
	if retT == nil || retT.Kind == types.KindVoid {
		if ct != nil && ct.Kind == types.KindFunc {
			retT = ct.Result
		}
	}
	retLL := "void"
	if retT != nil && retT.Kind != types.KindVoid {
		retLL = g.llType(retT)
	}
	fn := c.temp()
	c.emit(xm.StringCat("  ", fn, " = call ptr @xm_closure_fn(ptr ", callee, ")"))
	env := c.temp()
	c.emit(xm.StringCat("  ", env, " = call ptr @xm_closure_env(ptr ", callee, ")"))
	sig := []string{"ptr"}
	callArgs := []string{xm.StringCat("ptr ", env)}
	for i, a := range x.Args {
		var pt *types.Type
		if i < len(paramTs) {
			pt = paramTs[i]
		}
		v, vt := g.expr(a.Value)
		if pt != nil {
			v = g.convert(v, vt, pt, a.Value)
		}
		lt := "ptr"
		if pt != nil {
			lt = g.llType(pt)
		} else if vt != nil {
			lt = g.llType(vt)
		}
		if lt == "void" {
			lt = "ptr"
		}
		sig = append(sig, lt)
		callArgs = append(callArgs, xm.StringCat(lt, " ", v))
	}
	fsig := xm.StringCat(retLL, " (", strings.Join(sig, ", "), ")")
	if retLL == "void" {
		c.emit(xm.StringCat("  call ", fsig, " ", fn, "(", strings.Join(callArgs, ", "), ")"))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", callee, ")"))
		return "", types.Void
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ", fsig, " ", fn, "(", strings.Join(callArgs, ", "), ")"))
	c.emit(xm.StringCat("  call void @xm_release(ptr ", callee, ")"))
	return r, retT
}

func (g *gen) emitDynamicCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	// Unknown receiver / callee: evaluate args, call closure if present on method expr unknown.
	if me, ok := x.Fun.(*ast.MemberExpr); ok {
		recv, rt := g.expr(me.X)
		if len(x.Args) == 0 && resT != nil && resT.Kind == types.KindString {
			r := g.curFn.temp()
			g.curFn.emit(xm.StringCat("  ", r, " = call ptr @xm_obj_to_string(ptr ", recv, ")"))
			g.dropRef(recv)
			return r, types.String
		}
		g.dropTmp(recv, rt)
	}
	return "null", resT
}

func (g *gen) emitBuiltinCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	name := ci.Builtin
	if strings.HasPrefix(name, "method:") {
		return g.emitBuiltinMethod(x, ci, strings.TrimPrefix(name, "method:"), resT)
	}
	switch name {
	case "is":
		var recv ast.Expr
		if ci.RecvExpr != nil {
			recv = ci.RecvExpr
		} else if me, ok := x.Fun.(*ast.MemberExpr); ok {
			recv = me.X
		}
		v, rt := g.expr(recv)
		return g.emitIsCheck(v, rt, ci.Target, x)
	case "as":
		var recv ast.Expr
		if ci.RecvExpr != nil {
			recv = ci.RecvExpr
		} else if me, ok := x.Fun.(*ast.MemberExpr); ok {
			recv = me.X
		}
		v, rt := g.expr(recv)
		return g.emitAsCheck(v, rt, ci.Target, x)
	case "promise.resolve", "promise.reject":
		return g.emitPromiseFactory(x, ci, name == "promise.reject", resT)
	case "promise.all":
		return g.emitPromiseAll(x, resT)
	case "enum.type_name":
		td := ci.TypeDef
		nm := ""
		if td != nil {
			nm = td.Name
		}
		return g.stringGlobal(nm), types.String
	}
	return g.emitBuiltinFunc(x, name, resT)
}

func (g *gen) emitPromiseFactory(x *ast.CallExpr, ci *checker.CallInfo, reject bool, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	elem := types.Unknown
	if resT != nil && resT.Kind == types.KindPromise && resT.Elem != nil {
		elem = resT.Elem
	} else if ci != nil && ci.RecvType != nil && ci.RecvType.Elem != nil {
		elem = ci.RecvType.Elem
	}
	box := "null"
	if len(x.Args) > 0 {
		v, vt := g.expr(x.Args[0].Value)
		if !reject && elem.Kind != types.KindUnknown && elem.Kind != types.KindVoid {
			v = g.convert(v, vt, elem, x.Args[0].Value)
			vt = elem
		}
		box = g.boxValue(v, vt)
	}
	r := c.temp()
	fn := "xm_promise_resolve"
	if reject {
		fn = "xm_promise_reject"
	}
	c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", box, ")"))
	if box != "null" {
		g.dropRef(box)
	}
	return r, resT
}

func (g *gen) emitIsCheck(recv string, rt *types.Type, target *types.Type, x *ast.CallExpr) (string, *types.Type) {
	c := g.curFn
	defer g.dropRef(recv)
	if rt != nil && rt.Kind == types.KindUnknown {
		tid := runtimeTypeID(target)
		r := c.temp()
		target = g.subst(target)
		tid = runtimeTypeID(target)
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_box_is(ptr ", recv, ", i64 ", xm.I(tid), ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	}
	// Concrete receiver: compare static type id.
	srcT := runtimeTypeID(rt)
	dstT := runtimeTypeID(target)
	if srcT == dstT {
		return "true", types.Bool
	}
	if isRefType(rt) {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_type_is(ptr ", recv, ", i64 ", xm.I(dstT), ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	}
	return "false", types.Bool
}

func (g *gen) emitAsCheck(recv string, rt *types.Type, target *types.Type, x *ast.CallExpr) (string, *types.Type) {
	c := g.curFn
	if rt != nil && rt.Kind == types.KindUnknown {
		target = g.subst(target)
		tid := runtimeTypeID(target)
		r := c.temp()
		if isRefType(target) {
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_as_ref(ptr ", recv, ", i64 ", xm.I(tid), ")"))
		} else if target != nil && target.Kind == types.KindF64 {
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_as_f64(ptr ", recv, ", i64 ", xm.I(tid), ")"))
		} else {
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_as_i64(ptr ", recv, ", i64 ", xm.I(tid), ")"))
		}
		g.dropRef(recv)
		return r, types.Optional(target)
	}
	// Concrete receiver: wrap into optional if the type matches.
	same := runtimeTypeID(rt) == runtimeTypeID(target)
	_ = same
	var v string
	if isRefType(target) {
		v = recv
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
	} else {
		v = g.convert(recv, rt, target, x)
	}
	o := g.wrapOptional(v, target, types.Optional(target))
	g.dropRef(recv)
	return o, types.Optional(target)
}

func (g *gen) emitBuiltinFunc(x *ast.CallExpr, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	switch name {
	case "is":
		// handled elsewhere
	case "println", "print", "eprintln", "eprint":
		errOut := int64(0)
		if name == "eprintln" || name == "eprint" {
			errOut = 1
		}
		nl := name == "println" || name == "eprintln"
		for _, a := range x.Args {
			v, vt := g.expr(a.Value)
			g.printValue(v, vt, errOut)
		}
		if nl {
			c.emit(xm.StringCat("  call void @xm_print_nl(i64 ", xm.I(errOut), ")"))
		}
		return "", types.Void
	}
	return g.emitBuiltinFuncByName(x, name, resT)
}

func (g *gen) emitBuiltinFuncByName(x *ast.CallExpr, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	switch name {
	case "feature":
		on := false
		if len(x.Args) == 1 {
			if lit, ok := x.Args[0].Value.(*ast.StringLit); ok && g.info != nil && g.info.Features[lit.Value] {
				on = true
			}
		}
		if on {
			return "1", types.Bool
		}
		return "0", types.Bool
	case "sizeof":
		if len(x.Args) > 0 {
			t := g.typeOf(x.Args[0].Value)
			return xm.I(typeSize(t)), types.U128
		}
		return "0", resT
	case "print", "println", "eprint", "eprintln":
		errOut := int64(0)
		if strings.HasPrefix(name, "eprint") {
			errOut = 1
		}
		nl := strings.HasSuffix(name, "ln")
		for _, a := range x.Args {
			v, vt := g.expr(a.Value)
			g.printValue(v, vt, errOut)
		}
		if nl {
			c.emit(xm.StringCat("  call void @xm_print_nl(i64 ", xm.I(errOut), ")"))
		}
		return "", types.Void
	}
	return "null", resT
}

func (g *gen) printValue(val string, t *types.Type, toErr int64) {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	switch t.Kind {
	case types.KindString:
		c.emit(xm.StringCat("  call void @xm_print_str(ptr ", val, ", i64 ", xm.I(toErr), ")"))
		g.dropRef(val)
	case types.KindUnknown:
		c.emit(xm.StringCat("  call void @xm_box_to_string_print(ptr ", val, ", i64 ", xm.I(toErr), ")"))
		g.dropRef(val)
	case types.KindBool:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i1 ", val, " to i64"))
		c.emit(xm.StringCat("  call void @xm_print_bool(i64 ", i, ", i64 ", xm.I(toErr), ")"))
	case types.KindF64:
		c.emit(xm.StringCat("  call void @xm_print_f64(double ", val, ", i64 ", xm.I(toErr), ")"))
	case types.KindChar:
		i := c.temp()
		c.emit(xm.StringCat("  ", i, " = zext i32 ", val, " to i64"))
		c.emit(xm.StringCat("  call void @xm_print_char(i64 ", i, ", i64 ", xm.I(toErr), ")"))
	case types.KindDecimal:
		c.emit(xm.StringCat("  call void @xm_print_dec(ptr ", val, ", i64 ", xm.I(toErr), ")"))
		g.dropRef(val)
	case types.KindUint, types.KindByte:
		i := g.extendTo64(val, t, false)
		c.emit(xm.StringCat("  call void @xm_print_u64(i64 ", i, ", i64 ", xm.I(toErr), ")"))
	case types.KindInt:
		i := g.extendTo64(val, t, true)
		c.emit(xm.StringCat("  call void @xm_print_i64(i64 ", i, ", i64 ", xm.I(toErr), ")"))
	case types.KindEnum:
		s := g.toStringValue(val, t)
		c.emit(xm.StringCat("  call void @xm_print_str(ptr ", s, ", i64 ", xm.I(toErr), ")"))
		g.dropRef(s)
	case types.KindPointer:
		c.emit(xm.StringCat("  call void @xm_print_ptr(ptr ", val, ", i64 ", xm.I(toErr), ")"))
	case types.KindNil:
		c.emit(xm.StringCat("  call void @xm_print_ptr(ptr null, i64 ", xm.I(toErr), ")"))
	default:
		if isRefType(t) {
			c.emit(xm.StringCat("  call void @xm_print_obj(ptr ", val, ", i64 ", xm.I(toErr), ")"))
			g.dropRef(val)
		} else {
			c.emit(xm.StringCat("  call void @xm_print_i64(i64 ", val, ", i64 ", xm.I(toErr), ")"))
		}
	}
}

// ---------------------------------------------------------------------------
// Builtin methods on containers / strings / optionals / iterators
// ---------------------------------------------------------------------------

func (g *gen) emitBuiltinMethod(x *ast.CallExpr, ci *checker.CallInfo, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	var recv string
	var rt *types.Type
	if g.chainSet {
		recv = g.chainRecv
		rt = g.chainRecvT
		g.chainSet = false
	} else {
		recv, rt = g.expr(ci.RecvExpr)
	}
	if rt != nil && rt.Kind == types.KindPointer && rt.Elem != nil {
		rt = rt.Elem
	}
	// Optional unwrap on access for non-optional methods.
	if rt != nil && rt.Kind == types.KindOptional && name != "has_value" && name != "is_some" && name != "value" && name != "unwrap" && name != "value_or" && name != "clone" {
		inner, eT := g.unwrapOptionalOwned(recv, rt)
		recv = inner
		rt = eT
	}
	switch rt.Kind {
	case types.KindString:
		return g.emitStringMethod(x, recv, name, resT)
	case types.KindVector, types.KindArray:
		return g.emitSeqMethod(x, recv, rt, name, resT)
	case types.KindMap:
		return g.emitMapMethod(x, recv, rt, name, resT)
	case types.KindSet:
		return g.emitSetMethod(x, recv, rt, name, resT)
	case types.KindOptional:
		return g.emitOptionalMethod(x, recv, rt, name, resT)
	case types.KindDecimal:
		if name == "to_string" {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_to_str(ptr ", recv, ")"))
			return r, types.String
		}
	case types.KindEnum:
		if name == "name" {
			// Return enum member name by matching value.
			td := g.typeDefOfType(rt)
			if td != nil {
				val64 := g.toI64(recv, rt)
				result := g.stringGlobal("")
				for _, mem := range td.Members {
					is := c.temp()
					c.emit(xm.StringCat("  ", is, " = icmp eq i64 ", val64, ", ", xm.I(mem.Value)))
					sel := c.temp()
					nameS := g.stringGlobal(mem.Name)
					c.emit(xm.StringCat("  ", sel, " = select i1 ", is, ", ptr ", nameS, ", ptr ", result))
					result = sel
				}
				return result, types.String
			}
		}
	case types.KindPromise:
		if name == "then" || name == "catch" {
			return g.emitPromiseMethod(x, recv, name, resT)
		}
	case types.KindUnknown:
		if v, t, ok := g.emitReflectMethod(x, recv, name, resT); ok {
			return v, t
		}
		// Dynamic method on unknown: try to_string-like conversions.
		if name == "to_string" {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_to_string_public(ptr ", recv, ")"))
			g.dropRef(recv)
			return r, types.String
		}
		if name == "has_value" || name == "is_some" {
			// Not really applicable.
		}
	}
	// Receiver-consuming: drop the receiver temp.
	g.dropRef(recv)
	// Best-effort void result.
	return zeroLL(g.llType(g.ensureResT(resT))), resT
}

func (g *gen) ensureResT(t *types.Type) *types.Type {
	if t == nil {
		return types.Void
	}
	return t
}

func (g *gen) emitStringMethod(x *ast.CallExpr, recv, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	switch name {
	case "length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_len(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "byte_length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_byte_len(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "index_of":
		sub, st := g.expr(x.Args[0].Value)
		sub = g.convert(sub, st, types.String, x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_index_of(ptr ", recv, ", ptr ", sub, ")"))
		g.dropRef(sub)
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "substring":
		start := "0"
		length := "-1"
		if len(x.Args) >= 1 {
			sv, st := g.expr(x.Args[0].Value)
			start = g.toI64(sv, st)
		}
		if len(x.Args) >= 2 {
			lv, lt := g.expr(x.Args[1].Value)
			length = g.toI64(lv, lt)
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_substring(ptr ", recv, ", i64 ", start, ", i64 ", length, ")"))
		g.dropRef(recv)
		return r, types.String
	case "contains", "starts_with", "ends_with":
		arg, at := g.expr(x.Args[0].Value)
		arg = g.convert(arg, at, types.String, x.Args[0].Value)
		fn := "xm_str_contains"
		if name == "starts_with" {
			fn = "xm_str_starts_with"
		} else if name == "ends_with" {
			fn = "xm_str_ends_with"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "(ptr ", recv, ", ptr ", arg, ")"))
		g.dropRef(arg)
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	case "split":
		sep, st := g.expr(x.Args[0].Value)
		sep = g.convert(sep, st, types.String, x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_split(ptr ", recv, ", ptr ", sep, ")"))
		g.dropRef(sep)
		g.dropRef(recv)
		return r, types.Vector(types.String)
	case "trim", "to_lower", "to_upper", "clone", "to_string":
		if name == "to_string" {
			return recv, types.String
		}
		fn := "xm_str_trim"
		if name == "to_lower" {
			fn = "xm_str_to_lower"
		} else if name == "to_upper" {
			fn = "xm_str_to_upper"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.String
	case "replace":
		oldv, ot := g.expr(x.Args[0].Value)
		newv, nt := g.expr(x.Args[1].Value)
		oldv = g.convert(oldv, ot, types.String, x.Args[0].Value)
		newv = g.convert(newv, nt, types.String, x.Args[1].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_replace(ptr ", recv, ", ptr ", oldv, ", ptr ", newv, ")"))
		g.dropRef(oldv)
		g.dropRef(newv)
		g.dropRef(recv)
		return r, types.String
	case "is_empty":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_len(ptr ", recv, ")"))
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", r, ", 0"))
		return b, types.Bool
	case "char_at":
		idx, it := g.expr(x.Args[0].Value)
		iv := g.toI64(idx, it)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_char_at(ptr ", recv, ", i64 ", iv, ")"))
		g.dropRef(recv)
		tr := c.temp()
		c.emit(xm.StringCat("  ", tr, " = trunc i64 ", r, " to i32"))
		return tr, types.Char
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) truncToI32(r64 string) string {
	c := g.curFn
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = trunc i64 ", r64, " to i32"))
	return r
}

func (g *gen) emitSeqMethod(x *ast.CallExpr, recv string, rt *types.Type, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	isArr := rt.Kind == types.KindArray
	elemT := rt.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	sizeFn := "xm_vec_size"
	if isArr {
		sizeFn = "xm_array_len"
	}
	switch name {
	case "size", "length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @", sizeFn, "(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "is_empty":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @", sizeFn, "(ptr ", recv, ")"))
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", r, ", 0"))
		return b, types.Bool
	case "push":
		v, vt := g.expr(x.Args[0].Value)
		v = g.convert(v, vt, elemT, x.Args[0].Value)
		if elemT == nil || elemT.Kind == types.KindUnknown || isRefType(elemT) {
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
			c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", recv, ", ptr ", slot, ")"))
			g.dropTmp(v, elemT)
		} else {
			lt := g.llType(elemT)
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
			c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
			c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", recv, ", ptr ", slot, ")"))
		}
		g.dropRef(recv)
		return "", types.Void
	case "pop":
		if isArr {
			g.dropRef(recv)
			return zeroLL(g.llType(elemT)), elemT
		}
		if isRefType(elemT) {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_vec_pop_ref(ptr ", recv, ")"))
			g.dropRef(recv)
			return r, elemT
		}
		if elemT.Kind == types.KindF64 {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call double @xm_vec_pop_f64(ptr ", recv, ")"))
			g.dropRef(recv)
			return r, elemT
		}
		if elemT.Kind == types.KindBool {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_vec_pop_bool(ptr ", recv, ")"))
			g.dropRef(recv)
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
			return b, elemT
		}
		r64 := c.temp()
		c.emit(xm.StringCat("  ", r64, " = call i64 @xm_vec_pop_i64(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.convertInt64To(r64, elemT), elemT
	case "clear":
		c.emit(xm.StringCat("  call void @xm_vec_clear(ptr ", recv, ")"))
		g.dropRef(recv)
		return "", types.Void
	case "resize":
		nv, nt := g.expr(x.Args[0].Value)
		ni := g.toI64(nv, nt)
		c.emit(xm.StringCat("  call void @xm_vec_resize(ptr ", recv, ", i64 ", ni, ")"))
		g.dropRef(recv)
		return "", types.Void
	case "clone":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_vec_clone(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, rt
	case "contains":
		v, vt := g.expr(x.Args[0].Value)
		v = g.convert(v, vt, elemT, x.Args[0].Value)
		var valPtr string
		if isRefType(elemT) || elemT.Kind == types.KindUnknown {
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
			valPtr = slot
		} else if elemT.Kind == types.KindF64 {
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca double"))
			c.emit(xm.StringCat("  store double ", v, ", ptr ", slot))
			valPtr = slot
		} else {
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca i64"))
			if elemT.Kind == types.KindBool {
				z := c.temp()
				c.emit(xm.StringCat("  ", z, " = zext i1 ", v, " to i64"))
				c.emit(xm.StringCat("  store i64 ", z, ", ptr ", slot))
			} else {
				z := g.extendTo64(v, elemT, elemT.Kind == types.KindInt)
				c.emit(xm.StringCat("  store i64 ", z, ", ptr ", slot))
			}
			valPtr = slot
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_vec_contains(ptr ", recv, ", ptr ", valPtr, ", i64 ", xm.I(g.keyKind(elemT)), ")"))
		g.dropTmp(v, elemT)
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	case "get":
		iv, it := g.expr(x.Args[0].Value)
		ii := g.toI64(iv, it)
		p := c.temp()
		if isArr {
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", recv, ", i64 ", ii, ")"))
		} else {
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", recv, ", i64 ", ii, ")"))
		}
		v := g.loadFromAddr(p, elemT)
		g.dropRef(recv)
		return v, elemT
	case "set":
		iv, it := g.expr(x.Args[0].Value)
		ii := g.toI64(iv, it)
		v, vt := g.expr(x.Args[1].Value)
		v = g.convert(v, vt, elemT, x.Args[1].Value)
		p := c.temp()
		if isArr {
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", recv, ", i64 ", ii, ")"))
		} else {
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", recv, ", i64 ", ii, ")"))
		}
		lt := g.llType(elemT)
		if isRefType(elemT) {
			old := c.temp()
			c.emit(xm.StringCat("  ", old, " = load ptr, ptr ", p))
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
			c.emit(xm.StringCat("  store ptr ", v, ", ptr ", p))
			c.emit(xm.StringCat("  call void @xm_release(ptr ", old, ")"))
		} else {
			c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", p))
		}
		g.dropTmp(v, elemT)
		g.dropRef(recv)
		return "", types.Void
	case "for_each":
		fnVal, ft := g.expr(x.Args[0].Value)
		g.emitSeqForEach(recv, rt, fnVal, ft)
		g.dropRef(recv)
		c.emit(xm.StringCat("  call void @xm_release(ptr ", fnVal, ")"))
		return "", types.Void
	case "map", "filter":
		fnVal, ft := g.expr(x.Args[0].Value)
		res := g.emitSeqMapFilter(recv, rt, name, fnVal, ft, resT)
		g.dropRef(recv)
		c.emit(xm.StringCat("  call void @xm_release(ptr ", fnVal, ")"))
		return res, resT
	case "values", "keys":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_vec_clone(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Vector(elemT)
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

// invokeClosure1 calls a closure value with one argument value (already SSA).
func (g *gen) invokeClosure1(fnVal string, ft *types.Type, arg string, argT *types.Type) (string, *types.Type) {
	c := g.curFn
	retT := types.Unknown
	if ft != nil && ft.Kind == types.KindFunc && ft.Result != nil {
		retT = ft.Result
	}
	retLL := "void"
	if retT != nil && retT.Kind != types.KindVoid {
		retLL = g.llType(retT)
	}
	fn := c.temp()
	c.emit(xm.StringCat("  ", fn, " = call ptr @xm_closure_fn(ptr ", fnVal, ")"))
	env := c.temp()
	c.emit(xm.StringCat("  ", env, " = call ptr @xm_closure_env(ptr ", fnVal, ")"))
	argLL := g.llType(argT)
	if argLL == "void" {
		argLL = "ptr"
	}
	fsig := xm.StringCat(retLL, " (ptr, ", argLL, ")")
	if retLL == "void" {
		c.emit(xm.StringCat("  call ", fsig, " ", fn, "(ptr ", env, ", ", argLL, " ", arg, ")"))
		return "", types.Void
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ", fsig, " ", fn, "(ptr ", env, ", ", argLL, " ", arg, ")"))
	return r, retT
}

func (g *gen) emitSeqForEach(recv string, rt *types.Type, fnVal string, ft *types.Type) {
	c := g.curFn
	elemT := rt.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	idxSlot := g.allocI64(c, 0)
	lenv := c.temp()
	c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_vec_size(ptr ", recv, ")"))
	loopL := c.label("fe_loop")
	endL := c.label("fe_end")
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(loopL, ":"))
	c.terminated = false
	iv := c.temp()
	c.emit(xm.StringCat("  ", iv, " = load i64, ptr ", idxSlot))
	cmp := c.temp()
	c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", iv, ", ", lenv))
	bodyL := c.label("fe_body")
	c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	p := c.temp()
	c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", recv, ", i64 ", iv, ")"))
	v := g.loadFromAddr(p, elemT)
	g.invokeClosure1(fnVal, ft, v, elemT)
	g.dropTmp(v, elemT)
	nx := c.temp()
	c.emit(xm.StringCat("  ", nx, " = add i64 ", iv, ", 1"))
	c.emit(xm.StringCat("  store i64 ", nx, ", ptr ", idxSlot))
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) emitSeqMapFilter(recv string, rt *types.Type, kind string, fnVal string, ft *types.Type, resT *types.Type) string {
	c := g.curFn
	elemT := rt.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	var outElem *types.Type = types.Unknown
	if kind == "filter" {
		outElem = elemT
	} else if resT != nil && resT.Elem != nil {
		outElem = resT.Elem
	} else if ft != nil && ft.Kind == types.KindFunc && ft.Result != nil {
		outElem = ft.Result
	}
	out := c.temp()
	c.emit(xm.StringCat("  ", out, " = call ptr @xm_vec_new(i64 ", xm.I(elemSizeOf(outElem)), ", i64 ", xm.I(boolInt(isRefType(outElem))), ")"))
	idxSlot := g.allocI64(c, 0)
	lenv := c.temp()
	c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_vec_size(ptr ", recv, ")"))
	loopL := c.label("mf_loop")
	endL := c.label("mf_end")
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(loopL, ":"))
	c.terminated = false
	iv := c.temp()
	c.emit(xm.StringCat("  ", iv, " = load i64, ptr ", idxSlot))
	cmp := c.temp()
	c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", iv, ", ", lenv))
	bodyL := c.label("mf_body")
	c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	p := c.temp()
	c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", recv, ", i64 ", iv, ")"))
	v := g.loadFromAddr(p, elemT)
	rv, rvt := g.invokeClosure1(fnVal, ft, v, elemT)
	g.dropTmp(v, elemT)
	if kind == "filter" {
		ok := rv
		keepL := c.label("mf_keep")
		skipL := c.label("mf_skip")
		c.emit(xm.StringCat("  br i1 ", ok, ", label %", keepL, ", label %", skipL))
		c.emit(xm.StringCat(keepL, ":"))
		c.terminated = false
		g.pushIntoRaw(out, outElem, v)
		c.emit(xm.StringCat("  br label %", skipL))
		c.emit(xm.StringCat(skipL, ":"))
		c.terminated = false
	} else {
		g.pushIntoRaw(out, outElem, rv)
		g.dropTmp(rv, rvt)
	}
	nx := c.temp()
	c.emit(xm.StringCat("  ", nx, " = add i64 ", iv, ", 1"))
	c.emit(xm.StringCat("  store i64 ", nx, ", ptr ", idxSlot))
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	return out
}

func (g *gen) pushIntoRaw(out string, elemT *types.Type, v string) {
	c := g.curFn
	if elemT == nil || elemT.Kind == types.KindUnknown || isRefType(elemT) {
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", out, ", ptr ", slot, ")"))
		return
	}
	lt := g.llType(elemT)
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
	c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
	c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", out, ", ptr ", slot, ")"))
}

func (g *gen) emitMapMethod(x *ast.CallExpr, recv string, rt *types.Type, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	keyT, valT := rt.Key, rt.Val
	if keyT == nil {
		keyT = types.Unknown
	}
	if valT == nil {
		valT = types.Unknown
	}
	switch name {
	case "size", "length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_map_size(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "is_empty":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_map_size(ptr ", recv, ")"))
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", r, ", 0"))
		return b, types.Bool
	case "clear":
		c.emit(xm.StringCat("  call void @xm_map_clear(ptr ", recv, ")"))
		g.dropRef(recv)
		return "", types.Void
	case "contains", "has":
		kv, kt := g.expr(x.Args[0].Value)
		kv = g.convert(kv, kt, keyT, x.Args[0].Value)
		kptr := g.mapKeyPtr(keyT, kv)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_map_contains(ptr ", recv, ", ptr ", kptr, ")"))
		g.dropTmp(kv, keyT)
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	case "insert", "set":
		kv, kt := g.expr(x.Args[0].Value)
		kv = g.convert(kv, kt, keyT, x.Args[0].Value)
		vv, vt := g.expr(x.Args[1].Value)
		vv = g.convert(vv, vt, valT, x.Args[1].Value)
		kptr := g.mapKeyPtr(keyT, kv)
		vslot := c.temp()
		lt := g.llType(valT)
		if isRefType(valT) {
			c.emit(xm.StringCat("  ", vslot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", vv, ", ptr ", vslot))
		} else {
			c.emit(xm.StringCat("  ", vslot, " = alloca ", lt))
			c.emit(xm.StringCat("  store ", lt, " ", vv, ", ptr ", vslot))
		}
		c.emit(xm.StringCat("  call void @xm_map_insert(ptr ", recv, ", ptr ", kptr, ", ptr ", vslot, ")"))
		g.dropTmp(kv, keyT)
		g.dropTmp(vv, valT)
		g.dropRef(recv)
		return "", types.Void
	case "remove", "delete":
		kv, kt := g.expr(x.Args[0].Value)
		kv = g.convert(kv, kt, keyT, x.Args[0].Value)
		exists := c.temp()
		has := c.temp()
		kptr := g.mapKeyPtr(keyT, kv)
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_map_contains(ptr ", recv, ", ptr ", kptr, ")"))
		c.emit(xm.StringCat("  call void @xm_map_remove(ptr ", recv, ", ptr ", kptr, ")"))
		g.dropTmp(kv, keyT)
		g.dropRef(recv)
		_ = exists
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", has, ", 0"))
		return b, types.Bool
	case "get":
		kv, kt := g.expr(x.Args[0].Value)
		kv = g.convert(kv, kt, keyT, x.Args[0].Value)
		kptr := g.mapKeyPtr(keyT, kv)
		// Returns optional<V>: use runtime optional helpers.
		var opt string
		if isRefType(valT) || valT.Kind == types.KindUnknown {
			opt = c.temp()
			c.emit(xm.StringCat("  ", opt, " = call ptr @xm_map_get_opt_ref(ptr ", recv, ", ptr ", kptr, ")"))
		} else if valT.Kind == types.KindF64 {
			opt = c.temp()
			c.emit(xm.StringCat("  ", opt, " = call ptr @xm_map_get_opt_f64(ptr ", recv, ", ptr ", kptr, ")"))
		} else {
			opt = c.temp()
			c.emit(xm.StringCat("  ", opt, " = call ptr @xm_map_get_opt_i64(ptr ", recv, ", ptr ", kptr, ")"))
		}
		g.dropTmp(kv, keyT)
		g.dropRef(recv)
		return opt, resT
	case "clone":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_map_clone(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, rt
	case "keys", "values":
		// Build a vector by iterating entries.
		elemT := keyT
		if name == "values" {
			elemT = valT
		}
		out := c.temp()
		c.emit(xm.StringCat("  ", out, " = call ptr @xm_vec_new(i64 ", xm.I(elemSizeOf(elemT)), ", i64 ", xm.I(boolInt(isRefType(elemT))), ")"))
		idxSlot := g.allocI64(c, 0)
		lenv := c.temp()
		c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_map_size(ptr ", recv, ")"))
		loopL := c.label("mk_loop")
		endL := c.label("mk_end")
		c.emit(xm.StringCat("  br label %", loopL))
		c.emit(xm.StringCat(loopL, ":"))
		c.terminated = false
		iv := c.temp()
		c.emit(xm.StringCat("  ", iv, " = load i64, ptr ", idxSlot))
		cmp := c.temp()
		c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", iv, ", ", lenv))
		bodyL := c.label("mk_body")
		c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
		c.emit(xm.StringCat(bodyL, ":"))
		c.terminated = false
		at := "xm_map_key_at"
		if name == "values" {
			at = "xm_map_val_at"
		}
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @", at, "(ptr ", recv, ", i64 ", iv, ")"))
		// p points to the stored key/value slot, which is exactly what
		// xm_vec_push expects.
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", out, ", ptr ", p, ")"))
		nx := c.temp()
		c.emit(xm.StringCat("  ", nx, " = add i64 ", iv, ", 1"))
		c.emit(xm.StringCat("  store i64 ", nx, ", ptr ", idxSlot))
		c.emit(xm.StringCat("  br label %", loopL))
		c.emit(xm.StringCat(endL, ":"))
		c.terminated = false
		g.dropRef(recv)
		return out, types.Vector(elemT)
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

// storeRuntimeAs rebinds ptr to a temporary slot holding the element stored at
// a runtime container slot of type t, widening integer elements to i64 to match
// the set/map key representation.
func (g *gen) storeRuntimeAs(ptr string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		return ptr
	}
	slot := c.temp()
	switch {
	case isRefType(t):
		lt := "ptr"
		c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", ptr))
		c.emit(xm.StringCat("  store ptr ", v, ", ptr ", slot))
	case t.Kind == types.KindF64:
		c.emit(xm.StringCat("  ", slot, " = alloca double"))
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load double, ptr ", ptr))
		c.emit(xm.StringCat("  store double ", v, ", ptr ", slot))
	default:
		c.emit(xm.StringCat("  ", slot, " = alloca i64"))
		lt := g.llType(t)
		if lt == "i1" || lt == "i8" || lt == "i16" || lt == "i32" || lt == "i64" {
			raw := c.temp()
			c.emit(xm.StringCat("  ", raw, " = load ", lt, ", ptr ", ptr))
			z := g.extendTo64(raw, t, t.Kind == types.KindInt)
			c.emit(xm.StringCat("  store i64 ", z, ", ptr ", slot))
		} else {
			v := c.temp()
			c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", ptr))
			c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
		}
	}
	return slot
}

func (g *gen) mapKeyPtr(keyT *types.Type, kv string) string {
	c := g.curFn
	switch {
	case isRefType(keyT):
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", kv, ", ptr ", slot))
		return slot
	case keyT.Kind == types.KindF64:
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca double"))
		c.emit(xm.StringCat("  store double ", kv, ", ptr ", slot))
		return slot
	default:
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca i64"))
		var z string
		if keyT.Kind == types.KindBool {
			z = c.temp()
			c.emit(xm.StringCat("  ", z, " = zext i1 ", kv, " to i64"))
		} else {
			z = g.extendTo64(kv, keyT, keyT.Kind == types.KindInt)
		}
		c.emit(xm.StringCat("  store i64 ", z, ", ptr ", slot))
		return slot
	}
}

func (g *gen) emitSetMethod(x *ast.CallExpr, recv string, rt *types.Type, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	elemT := rt.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	switch name {
	case "size", "length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_set_size(ptr ", recv, ")"))
		g.dropRef(recv)
		return g.truncToI32(r), types.I32
	case "is_empty":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_set_size(ptr ", recv, ")"))
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", r, ", 0"))
		return b, types.Bool
	case "insert", "add":
		v, vt := g.expr(x.Args[0].Value)
		v = g.convert(v, vt, elemT, x.Args[0].Value)
		ptr := g.mapKeyPtr(elemT, v)
		c.emit(xm.StringCat("  call void @xm_set_insert(ptr ", recv, ", ptr ", ptr, ")"))
		g.dropTmp(v, elemT)
		g.dropRef(recv)
		return "", types.Void
	case "contains":
		v, vt := g.expr(x.Args[0].Value)
		v = g.convert(v, vt, elemT, x.Args[0].Value)
		ptr := g.mapKeyPtr(elemT, v)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_set_contains(ptr ", recv, ", ptr ", ptr, ")"))
		g.dropTmp(v, elemT)
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	case "remove", "delete":
		v, vt := g.expr(x.Args[0].Value)
		v = g.convert(v, vt, elemT, x.Args[0].Value)
		ptr := g.mapKeyPtr(elemT, v)
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_set_contains(ptr ", recv, ", ptr ", ptr, ")"))
		c.emit(xm.StringCat("  call void @xm_set_remove(ptr ", recv, ", ptr ", ptr, ")"))
		g.dropTmp(v, elemT)
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", has, ", 0"))
		return b, types.Bool
	case "clear":
		c.emit(xm.StringCat("  call void @xm_set_clear(ptr ", recv, ")"))
		g.dropRef(recv)
		return "", types.Void
	case "clone":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_set_clone(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, rt
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) emitOptionalMethod(x *ast.CallExpr, recv string, rt *types.Type, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	elemT := rt.Elem
	if elemT == nil {
		elemT = types.Unknown
	}
	switch name {
	case "has_value", "is_some":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_opt_has(ptr ", recv, ")"))
		g.dropRef(recv)
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b, types.Bool
	case "value", "unwrap":
		data := c.temp()
		c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", recv, ")"))
		lt := g.llType(elemT)
		if lt == "void" {
			lt = "ptr"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", data))
		if isRefType(elemT) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", r, ")"))
		}
		g.dropRef(recv)
		return r, elemT
	case "value_or":
		def, dt := g.expr(x.Args[0].Value)
		def = g.convert(def, dt, elemT, x.Args[0].Value)
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", recv, ")"))
		cond := c.temp()
		c.emit(xm.StringCat("  ", cond, " = icmp ne i64 ", has, ", 0"))
		lt := g.llType(elemT)
		if lt == "void" {
			lt = "ptr"
		}
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ", lt))
		c.emit(xm.StringCat("  store ", lt, " ", def, ", ptr ", slot))
		thenL := c.label("opt_then")
		endL := c.label("opt_end")
		c.emit(xm.StringCat("  br i1 ", cond, ", label %", thenL, ", label %", endL))
		c.emit(xm.StringCat(thenL, ":"))
		c.terminated = false
		data := c.temp()
		c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", recv, ")"))
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", data))
		if isRefType(elemT) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
		}
		c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", slot))
		c.emit(xm.StringCat("  br label %", endL))
		c.emit(xm.StringCat(endL, ":"))
		c.terminated = false
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", slot))
		g.dropRef(recv)
		g.dropTmp(def, elemT)
		return r, elemT
	case "clone":
		return recv, rt
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) emitPromiseMethod(x *ast.CallExpr, recv, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	if (name == "then" || name == "catch") && len(x.Args) == 1 {
		fnVal, ft := g.expr(x.Args[0].Value)
		st := c.temp()
		c.emit(xm.StringCat("  ", st, " = call i64 @xm_promise_state(ptr ", recv, ")"))
		rejected := c.temp()
		c.emit(xm.StringCat("  ", rejected, " = icmp eq i64 ", st, ", 2"))
		outSlot := c.temp()
		c.emit(xm.StringCat("  ", outSlot, " = alloca ptr"))
		rejL := c.label("promise_rej")
		okL := c.label("promise_ok")
		doneL := c.label("promise_done")
		c.emit(xm.StringCat("  br i1 ", rejected, ", label %", rejL, ", label %", okL))
		if name == "then" {
			c.emit(xm.StringCat(rejL, ":"))
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", recv, ")"))
			c.emit(xm.StringCat("  store ptr ", recv, ", ptr ", outSlot))
			c.emit(xm.StringCat("  br label %", doneL))
			c.emit(xm.StringCat(okL, ":"))
			val := c.temp()
			c.emit(xm.StringCat("  ", val, " = call ptr @xm_promise_await(ptr ", recv, ")"))
			rv, rvt := g.invokeClosureRaw1(fnVal, ft, val)
			boxed := rv
			if rvt != nil && rvt.Kind != types.KindUnknown && rvt.Kind != types.KindVoid {
				boxed = g.boxValue(rv, rvt)
			}
			res := c.temp()
			c.emit(xm.StringCat("  ", res, " = call ptr @xm_promise_resolve(ptr ", boxed, ")"))
			c.emit(xm.StringCat("  store ptr ", res, ", ptr ", outSlot))
			g.dropRef(val)
			c.emit(xm.StringCat("  br label %", doneL))
		} else {
			c.emit(xm.StringCat(rejL, ":"))
			errBox := c.temp()
			c.emit(xm.StringCat("  ", errBox, " = call ptr @xm_promise_error_box(ptr ", recv, ")"))
			rv, rvt := g.invokeClosureRaw1(fnVal, ft, errBox)
			boxed := rv
			if rvt != nil && rvt.Kind != types.KindUnknown && rvt.Kind != types.KindVoid {
				boxed = g.boxValue(rv, rvt)
			}
			res := c.temp()
			c.emit(xm.StringCat("  ", res, " = call ptr @xm_promise_resolve(ptr ", boxed, ")"))
			c.emit(xm.StringCat("  store ptr ", res, ", ptr ", outSlot))
			c.emit(xm.StringCat("  br label %", doneL))
			c.emit(xm.StringCat(okL, ":"))
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", recv, ")"))
			c.emit(xm.StringCat("  store ptr ", recv, ", ptr ", outSlot))
			c.emit(xm.StringCat("  br label %", doneL))
		}
		c.emit(xm.StringCat(doneL, ":"))
		out := c.temp()
		c.emit(xm.StringCat("  ", out, " = load ptr, ptr ", outSlot))
		g.dropRef(fnVal)
		g.dropRef(recv)
		return out, resT
	}
	g.dropRef(recv)
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) emitPromiseAll(x *ast.CallExpr, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	if len(x.Args) == 0 {
		empty := c.temp()
		c.emit(xm.StringCat("  ", empty, " = call ptr @xm_vec_new(i64 8, i64 1)"))
		box := g.boxValue(empty, types.Vector(types.Unknown))
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_promise_resolve(ptr ", box, ")"))
		return p, resT
	}
	v, vt := g.expr(x.Args[0].Value)
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_promise_all(ptr ", v, ")"))
	g.dropTmp(v, vt)
	return r, resT
}

func (g *gen) invokeClosureRaw1(fnVal string, ft *types.Type, val string) (string, *types.Type) {
	c := g.curFn
	retT := types.Unknown
	if ft != nil && ft.Kind == types.KindFunc && ft.Result != nil {
		retT = ft.Result
	}
	retLL := "void"
	if retT != nil && retT.Kind != types.KindVoid {
		retLL = g.llType(retT)
	}
	fn := c.temp()
	c.emit(xm.StringCat("  ", fn, " = call ptr @xm_closure_fn(ptr ", fnVal, ")"))
	env := c.temp()
	c.emit(xm.StringCat("  ", env, " = call ptr @xm_closure_env(ptr ", fnVal, ")"))
	fsig := xm.StringCat(retLL, " (ptr, ptr)")
	if retLL == "void" {
		c.emit(xm.StringCat("  call ", fsig, " ", fn, "(ptr ", env, ", ptr ", val, ")"))
		return "null", types.Void
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ", fsig, " ", fn, "(ptr ", env, ", ptr ", val, ")"))
	return r, retT
}

// ---------------------------------------------------------------------------
// Variadic argument vector construction
// ---------------------------------------------------------------------------

func (g *gen) buildVariadic(args []ast.CallArg) string {
	c := g.curFn
	vec := c.temp()
	c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 1)"))
	for _, a := range args {
		if a.Spread {
			// Spread vector/array into variadic args: iterate and push each boxed element.
			g.spreadIntoVector(vec, a.Value)
			continue
		}
		v, vt := g.expr(a.Value)
		box := g.boxValue(v, vt)
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", box, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
		g.dropRef(box)
		if isRefType(vt) && box != v {
			g.dropRef(v)
		}
	}
	return vec
}

func (g *gen) spreadIntoVector(vec string, e ast.Expr) {
	g.spreadIntoSeq(vec, types.KindVector, types.Unknown, e)
}

// spreadIntoSeq appends elements of a vector/array (or an unknown value) into
// a target vector container, converting each element to targetElemT.
func (g *gen) spreadIntoSeq(vec string, targetKind types.Kind, targetElemT *types.Type, e ast.Expr) {
	c := g.curFn
	sv, st := g.expr(e)
	_ = targetKind
	if st == nil || (st.Kind != types.KindVector && st.Kind != types.KindArray) {
		box := g.boxValue(sv, st)
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", box, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
		g.dropRef(box)
		if isRefType(st) && box != sv {
			g.dropRef(sv)
		}
		return
	}
	srcElemT := st.Elem
	if srcElemT == nil {
		srcElemT = types.Unknown
	}
	dstElemT := targetElemT
	if dstElemT == nil {
		dstElemT = srcElemT
	}
	idxSlot := g.allocI64(c, 0)
	lenv := c.temp()
	if st.Kind == types.KindArray {
		c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_array_len(ptr ", sv, ")"))
	} else {
		c.emit(xm.StringCat("  ", lenv, " = call i64 @xm_vec_size(ptr ", sv, ")"))
	}
	loopL := c.label("spread_loop")
	bodyL := c.label("spread_body")
	endL := c.label("spread_end")
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(loopL, ":"))
	c.terminated = false
	iv := c.temp()
	c.emit(xm.StringCat("  ", iv, " = load i64, ptr ", idxSlot))
	cmp := c.temp()
	c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", iv, ", ", lenv))
	c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	p := c.temp()
	if st.Kind == types.KindArray {
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", sv, ", i64 ", iv, ")"))
	} else {
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", sv, ", i64 ", iv, ")"))
	}
	ev := g.loadFromAddr(p, srcElemT)
	ev = g.convert(ev, srcElemT, dstElemT, e)
	g.pushInto(vec, dstElemT, ev, e)
	nx := c.temp()
	c.emit(xm.StringCat("  ", nx, " = add i64 ", iv, ", 1"))
	c.emit(xm.StringCat("  store i64 ", nx, ", ptr ", idxSlot))
	c.emit(xm.StringCat("  br label %", loopL))
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	g.dropRef(sv)
}

// ---------------------------------------------------------------------------
// Type conversions (constructed calls `T(x)`)
// ---------------------------------------------------------------------------

func (g *gen) emitConvertCall(x *ast.CallExpr, ci *checker.CallInfo, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	target := g.subst(ci.Target)
	if target == nil {
		target = g.subst(resT)
	}
	if target == nil {
		if len(x.Args) == 0 {
			return "null", resT
		}
		v, vt := g.expr(x.Args[0].Value)
		return v, vt
	}
	switch target.Kind {
	case types.KindVector, types.KindArray, types.KindMap, types.KindSet, types.KindOptional:
		if len(x.Args) == 0 {
			return g.emitInitList(&ast.InitListExpr{Base: x.Base}, target)
		}
		// Construct from an existing container or literal elements.
		if len(x.Args) == 1 {
			v, vt := g.expr(x.Args[0].Value)
			if vt != nil && (vt.Kind == types.KindVector || vt.Kind == types.KindArray || vt.Kind == types.KindSet) {
				// Same runtime representation; pass through when compatible.
				// Convert vector<unknown> from variadic (unknown boxes) when needed.
				return v, target
			}
			if target.Kind == types.KindOptional {
				v = g.convert(v, vt, target.Elem, x.Args[0].Value)
				return g.wrapOptional(v, target.Elem, target), target
			}
			if vt != nil && vt.Kind == types.KindUnknown && target.Kind == types.KindVector {
				// `vector<unknown>(x)` where x is a vector stored in a box.
				return v, target
			}
		}
		// Multiple elements.
		il := &ast.InitListExpr{Base: x.Base}
		for _, a := range x.Args {
			il.Elems = append(il.Elems, ast.InitElem{Value: a.Value})
		}
		return g.emitInitList(il, target)
	case types.KindClass, types.KindStruct:
		if len(x.Args) == 0 {
			if td := g.typeDefOfType(target); td != nil {
				return g.emitImplicitCtorCall(td, x, nil, nil, resT)
			}
		}
		if len(x.Args) == 1 {
			v, vt := g.expr(x.Args[0].Value)
			if vt != nil && vt.Kind == types.KindUnknown {
				un := g.unboxValue(v, target)
				if isRefType(target) {
					c.emit(xm.StringCat("  call void @xm_retain(ptr ", un, ")"))
				}
				g.dropRef(v)
				return un, target
			}
			if isRefType(vt) && isRefType(target) {
				// Downcast / upcast: runtime pointer unchanged.
				return v, target
			}
		}
		// Fall through to constructor-style call if a class.
		if td := g.typeDefOfType(target); td != nil {
			if fn := g.findDefaultCtor(td, len(x.Args)); fn != nil {
				var args []string
				args = append(args, "")
				_ = args
				obj := c.temp()
				c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(g.slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
				var cargs []string
				cargs = append(cargs, xm.StringCat("ptr ", obj))
				var dropVals []string
				var dropTypes []*types.Type
				for i, a := range x.Args {
					av, at := g.expr(a.Value)
					lt := g.llType(at)
					var pt *types.Type
					if i < len(fn.Params) {
						pt = fn.Params[i].Type
						av = g.convert(av, at, pt, a.Value)
						lt = g.llType(pt)
					}
					if lt == "void" {
						lt = "ptr"
					}
					cargs = append(cargs, xm.StringCat(lt, " ", av))
					dropVals = append(dropVals, av)
					dropTypes = append(dropTypes, pt)
				}
				c.emit(xm.StringCat("  call void @", g.funcName(fn), "(", strings.Join(cargs, ", "), ")"))
				for i, av := range dropVals {
					if dt := dropTypes[i]; dt != nil && isRefType(dt) {
						g.dropRef(av)
					}
				}
				return obj, target
			}
			return g.emitImplicitCtorCall(td, x, nil, nil, resT)
		}
	}
	if len(x.Args) == 0 {
		return zeroLL(g.llType(target)), target
	}
	// Exactly one argument: scalar conversion.
	v, vt := g.expr(x.Args[0].Value)
	if vt != nil && vt.Kind == types.KindUnknown && target.Kind == types.KindString {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_box_to_string_public(ptr ", v, ")"))
		g.dropRef(v)
		return r, target
	}
	if target.Kind == types.KindString {
		var r string
		switch vt.Kind {
		case types.KindString:
			r = v
		case types.KindInt:
			r = c.temp()
			ext := g.extendTo64(v, vt, true)
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_i64(i64 ", ext, ")"))
		case types.KindUint, types.KindByte:
			r = c.temp()
			ext := g.extendTo64(v, vt, false)
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_u64(i64 ", ext, ")"))
		case types.KindF64:
			r = c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_f64(double ", v, ")"))
		case types.KindBool:
			r = c.temp()
			i := c.temp()
			c.emit(xm.StringCat("  ", i, " = zext i1 ", v, " to i64"))
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_bool(i64 ", i, ")"))
		case types.KindChar:
			r = c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_char(i64 ", g.toI64(v, vt), ")"))
		case types.KindDecimal:
			r = c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_to_str(ptr ", v, ")"))
			g.dropRef(v)
		case types.KindEnum:
			r = g.toStringValue(v, vt)
		default:
			if isRefType(vt) {
				r = c.temp()
				c.emit(xm.StringCat("  ", r, " = call ptr @xm_obj_to_string(ptr ", v, ")"))
				g.dropRef(v)
			} else {
				r = g.toStringValue(v, vt)
			}
		}
		return r, types.String
	}
	if target.Kind == types.KindDecimal {
		switch vt.Kind {
		case types.KindDecimal:
			return v, target
		case types.KindString:
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_str(ptr ", v, ")"))
			g.dropRef(v)
			return r, target
		case types.KindF64:
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_f64(double ", v, ")"))
			return r, target
		default:
			i := g.toI64(v, vt)
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_dec_from_i64(i64 ", i, ")"))
			return r, target
		}
	}
	if target.Kind == types.KindBool {
		if vt.Kind == types.KindBool {
			return v, target
		}
		if vt.Kind == types.KindUnknown {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_box_to_bool(ptr ", v, ")"))
			g.dropRef(v)
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
			return b, target
		}
		if isRefType(vt) {
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp ne ptr ", v, ", null"))
			g.dropRef(v)
			return b, target
		}
		if vt.Kind == types.KindF64 {
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = fcmp une double ", v, ", 0.0"))
			return b, target
		}
		lt := g.llType(vt)
		if lt == "i1" {
			return v, target
		}
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne ", lt, " ", v, ", ", zeroLL(lt)))
		return b, target
	}
	if target.Kind == types.KindChar || target.IsNumeric() {
		if vt.Kind == types.KindString {
			if target.Kind == types.KindChar {
				idx := c.temp()
				c.emit(xm.StringCat("  ", idx, " = call i64 @xm_str_char_at(ptr ", v, ", i64 0)"))
				g.dropRef(v)
				return g.convertInt64To(idx, target), target
			}
			if target.Kind == types.KindF64 {
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call double @xm_str_to_f64(ptr ", v, ")"))
				g.dropRef(v)
				return r, target
			}
			if target.Kind == types.KindUint || target.Kind == types.KindByte {
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_to_u64(ptr ", v, ")"))
				g.dropRef(v)
				return g.convertInt64To(r, target), target
			}
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_to_i64(ptr ", v, ")"))
			g.dropRef(v)
			return g.convertInt64To(r, target), target
		}
		if vt.Kind == types.KindBool {
			r := c.temp()
			if target.Kind == types.KindF64 {
				c.emit(xm.StringCat("  ", r, " = uitofp i1 ", v, " to double"))
				return r, target
			}
			c.emit(xm.StringCat("  ", r, " = zext i1 ", v, " to ", g.llType(target)))
			return r, target
		}
		if vt.Kind == types.KindUnknown {
			un := g.unboxValue(v, target)
			g.dropRef(v)
			return un, target
		}
		if isRefType(vt) {
			// Object to numeric: try to_string then parse? Return 0 fallback.
			g.dropRef(v)
			return zeroLL(g.llType(target)), target
		}
		return g.convert(v, vt, target, x.Args[0].Value), target
	}
	if target.Kind == types.KindPointer {
		if vt.Kind == types.KindNil {
			return "null", target
		}
		v = g.convert(v, vt, target, x.Args[0].Value)
		return v, target
	}
	// Box any concrete value into unknown, including reference types.
	if target.Kind == types.KindUnknown {
		if vt != nil && vt.Kind == types.KindUnknown {
			return v, target
		}
		return g.boxValue(v, vt), target
	}
	// Reference conversions / interface casts.
	if isRefType(target) {
		if isRefType(vt) || vt.Kind == types.KindNil {
			return v, target
		}
	}
	return v, target
}

var _ = strings.TrimSpace
