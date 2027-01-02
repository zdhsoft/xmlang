package codegen

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

func (g *gen) i64Arg(x *ast.CallExpr, i int, def string) string {
	if i >= len(x.Args) {
		return def
	}
	v, t := g.expr(x.Args[i].Value)
	return g.toI64(v, t)
}

func (g *gen) strCallArg(x *ast.CallExpr, i int, def string) string {
	if i >= len(x.Args) {
		if def != "" {
			return def
		}
		return "null"
	}
	v, t := g.expr(x.Args[i].Value)
	return g.convert(v, t, types.String, x.Args[i].Value)
}

func (g *gen) utf8Enc() string {
	return g.stringGlobal("utf8")
}

func (g *gen) truncI32(r64 string) string {
	return g.truncToI32(r64)
}

func (g *gen) i64Bool(v string) string {
	c := g.curFn
	b := c.temp()
	c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", v, ", 0"))
	return b
}

func (g *gen) loadChanSlot(slot string, t *types.Type) string {
	c := g.curFn
	if t == nil {
		t = types.Unknown
	}
	if t.Kind == types.KindBool {
		raw := c.temp()
		c.emit(xm.StringCat("  ", raw, " = load i8, ptr ", slot))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = trunc i8 ", raw, " to i1"))
		return r
	}
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = load ", lt, ", ptr ", slot))
	if isRefType(t) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", r, ")"))
	}
	return r
}

func (g *gen) storeChanSlot(slot, val string, t *types.Type) {
	c := g.curFn
	if t != nil && t.Kind == types.KindBool {
		raw := c.temp()
		c.emit(xm.StringCat("  ", raw, " = zext i1 ", val, " to i8"))
		c.emit(xm.StringCat("  store i8 ", raw, ", ptr ", slot))
		return
	}
	lt := "ptr"
	if t != nil {
		lt = g.llType(t)
		if lt == "void" {
			lt = "ptr"
		}
	}
	c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", slot))
}

func (g *gen) chanElemSize(t *types.Type) (esz, eref string) {
	if t == nil || isRefType(t) {
		return "8", "1"
	}
	if t.Kind == types.KindBool {
		return "1", "0"
	}
	switch g.llType(t) {
	case "i8":
		return "1", "0"
	case "i16":
		return "2", "0"
	case "i32":
		return "4", "0"
	default:
		return "8", "0"
	}
}

func (g *gen) emitRecv(x *ast.RecvExpr) (string, *types.Type) {
	c := g.curFn
	ch, _ := g.expr(x.X)
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca [16 x i8], align 8"))
	ok := c.temp()
	c.emit(xm.StringCat("  ", ok, " = call i64 @xm_chan_recv(ptr ", ch, ", ptr ", slot, ")"))
	resT := g.typeOf(x)
	elemT := types.Unknown
	if ct := g.typeOf(x.X); ct != nil && ct.Elem != nil {
		elemT = ct.Elem
	}
	val := g.loadChanSlot(slot, elemT)
	g.dropRef(ch)
	if x.CommaOk {
		tup := g.makeTuple([]string{val, g.i64Bool(ok)}, []*types.Type{elemT, types.Bool})
		return tup, resT
	}
	return val, elemT
}

func (g *gen) makeTuple(vals []string, ts []*types.Type) string {
	c := g.curFn
	vec := c.temp()
	c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 1)"))
	for i, v := range vals {
		box := g.boxValue(v, ts[i])
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", box, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
		g.dropRef(box)
	}
	return vec
}

func (g *gen) emitSend(s *ast.SendStmt) {
	c := g.curFn
	ch, _ := g.expr(s.Chan)
	v, vt := g.expr(s.Value)
	elemT := vt
	if ct := g.typeOf(s.Chan); ct != nil && ct.Elem != nil {
		elemT = ct.Elem
		v = g.convert(v, vt, elemT, s.Value)
	}
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = alloca [16 x i8], align 8"))
	g.storeChanSlot(slot, v, elemT)
	c.emit(xm.StringCat("  call void @xm_chan_send(ptr ", ch, ", ptr ", slot, ")"))
	g.dropTmp(v, elemT)
	g.dropRef(ch)
}

func (g *gen) emitMake(x *ast.CallExpr, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	elem := types.Unknown
	if resT != nil && resT.Elem != nil {
		elem = resT.Elem
	}
	capv := "0"
	if len(x.Args) >= 2 {
		v, t := g.expr(x.Args[1].Value)
		capv = g.toI64(v, t)
	}
	esz, eref := g.chanElemSize(elem)
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_chan_make(i64 ", esz, ", i64 ", eref, ", i64 ", capv, ")"))
	return r, resT
}

func (g *gen) emitClose(x *ast.CallExpr) (string, *types.Type) {
	c := g.curFn
	if len(x.Args) > 0 {
		ch, _ := g.expr(x.Args[0].Value)
		c.emit(xm.StringCat("  call void @xm_chan_close(ptr ", ch, ")"))
		g.dropRef(ch)
	}
	return "", types.Void
}

func (g *gen) chanLenOrCap(recv, name string) (string, *types.Type) {
	c := g.curFn
	r := c.temp()
	fn := "xm_chan_len"
	if name == "cap" {
		fn = "xm_chan_cap"
	}
	c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "(ptr ", recv, ")"))
	g.dropRef(recv)
	return g.truncI32(r), types.I32
}

func (g *gen) packSlotIR(buf *strings.Builder, i int, t *types.Type, loadName string) {
	lt := "ptr"
	if t != nil {
		lt = g.llType(t)
		if lt == "void" {
			lt = "ptr"
		}
	}
	off := xm.I(int64(i * 16))
	buf.WriteString(xm.StringCat("  %s", xm.I(i), " = getelementptr inbounds i8, ptr %pack, i64 ", off, "\n"))
	if t != nil && t.Kind == types.KindBool {
		buf.WriteString(xm.StringCat("  %b", xm.I(i), " = load i8, ptr %s", xm.I(i), "\n"))
		buf.WriteString(xm.StringCat("  ", loadName, " = trunc i8 %b", xm.I(i), " to i1\n"))
		return
	}
	buf.WriteString(xm.StringCat("  ", loadName, " = load ", lt, ", ptr %s", xm.I(i), "\n"))
}

func (g *gen) storePack(pack string, i int, val string, t *types.Type) {
	c := g.curFn
	slot := c.temp()
	c.emit(xm.StringCat("  ", slot, " = getelementptr inbounds i8, ptr ", pack, ", i64 ", xm.I(int64(i*16))))
	g.storeChanSlot(slot, val, t)
}

func (g *gen) emitGo(s *ast.GoStmt) {
	c := g.curFn
	call, ok := s.Call.(*ast.CallExpr)
	if !ok {
		v, t := g.expr(s.Call)
		g.dropTmp(v, t)
		return
	}
	ci := g.info.Calls[call]
	g.lambdaSeq++
	id := xm.I(g.lambdaSeq)
	thunk := xm.StringCat("xm_go_thunk_", id)
	var packVals []string
	var packTypes []*types.Type
	var callIR strings.Builder

	if ci != nil && ci.Kind == checker.CallFree && ci.Func != nil {
		fn := ci.Func
		for i, a := range call.Args {
			v, vt := g.expr(a.Value)
			pt := vt
			if i < len(fn.Params) {
				pt = fn.Params[i].Type
				v = g.convert(v, vt, pt, a.Value)
			}
			if isRefType(pt) {
				c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
			}
			packVals = append(packVals, v)
			packTypes = append(packTypes, pt)
		}
		var loads []string
		for i, t := range packTypes {
			lt := g.llType(t)
			if lt == "void" {
				lt = "ptr"
			}
			ld := xm.StringCat("%a", xm.I(i))
			g.packSlotIR(&callIR, i, t, ld)
			loads = append(loads, xm.StringCat(lt, " ", ld))
		}
		rt := fn.Result
		name := g.funcName(fn)
		if rt == nil || rt.Kind == types.KindVoid {
			callIR.WriteString(xm.StringCat("  call void @", name, "(", strings.Join(loads, ", "), ")\n"))
		} else {
			callIR.WriteString(xm.StringCat("  %r = call ", g.llType(rt), " @", name, "(", strings.Join(loads, ", "), ")\n"))
			if isRefType(rt) {
				callIR.WriteString("  call void @xm_release(ptr %r)\n")
			}
		}
		for i, t := range packTypes {
			if isRefType(t) {
				callIR.WriteString(xm.StringCat("  call void @xm_release(ptr %a", xm.I(i), ")\n"))
			}
		}
	} else {
		fnv, ft := g.expr(call.Fun)
		if ft == nil && ci != nil {
			ft = ci.FuncType
		}
		if isRefType(ft) || ft == nil {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", fnv, ")"))
			ft = types.Unknown
			if ci != nil && ci.FuncType != nil {
				ft = ci.FuncType
			}
		}
		packVals = append(packVals, fnv)
		packTypes = append(packTypes, ft)
		var paramTs []*types.Type
		if ft != nil && ft.Kind == types.KindFunc {
			paramTs = ft.ParamTypes
		} else if ct := g.typeOf(call.Fun); ct != nil && ct.Kind == types.KindFunc {
			paramTs = ct.ParamTypes
		}
		for i, a := range call.Args {
			v, vt := g.expr(a.Value)
			pt := vt
			if i < len(paramTs) && paramTs[i] != nil {
				pt = paramTs[i]
				v = g.convert(v, vt, pt, a.Value)
			}
			if isRefType(pt) {
				c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
			}
			packVals = append(packVals, v)
			packTypes = append(packTypes, pt)
		}
		callIR.WriteString("  %s0 = getelementptr inbounds i8, ptr %pack, i64 0\n")
		callIR.WriteString("  %cl = load ptr, ptr %s0\n")
		callIR.WriteString("  %fp = call ptr @xm_closure_fn(ptr %cl)\n")
		callIR.WriteString("  %ep = call ptr @xm_closure_env(ptr %cl)\n")
		sig := []string{"ptr"}
		args := []string{"ptr %ep"}
		retLL := "void"
		if ft != nil && ft.Kind == types.KindFunc && ft.Result != nil && ft.Result.Kind != types.KindVoid {
			retLL = g.llType(ft.Result)
		}
		for i := 1; i < len(packTypes); i++ {
			t := packTypes[i]
			lt := g.llType(t)
			if lt == "void" {
				lt = "ptr"
			}
			ld := xm.StringCat("%a", xm.I(i))
			g.packSlotIR(&callIR, i, t, ld)
			sig = append(sig, lt)
			args = append(args, xm.StringCat(lt, " ", ld))
		}
		fsig := xm.StringCat(retLL, " (", strings.Join(sig, ", "), ")")
		if retLL == "void" {
			callIR.WriteString(xm.StringCat("  call ", fsig, " %fp(", strings.Join(args, ", "), ")\n"))
		} else {
			callIR.WriteString(xm.StringCat("  %rr = call ", fsig, " %fp(", strings.Join(args, ", "), ")\n"))
			if ft != nil && ft.Kind == types.KindFunc && isRefType(ft.Result) {
				callIR.WriteString("  call void @xm_release(ptr %rr)\n")
			}
		}
		callIR.WriteString("  call void @xm_release(ptr %cl)\n")
		for i := 1; i < len(packTypes); i++ {
			if isRefType(packTypes[i]) {
				callIR.WriteString(xm.StringCat("  call void @xm_release(ptr %a", xm.I(i), ")\n"))
			}
		}
	}

	n := len(packVals)
	if n == 0 {
		n = 1
	}
	pack := c.temp()
	c.emit(xm.StringCat("  ", pack, " = call ptr @malloc(i64 ", xm.I(int64(n*16)), ")"))
	for i, v := range packVals {
		g.storePack(pack, i, v, packTypes[i])
	}
	var thunkIR strings.Builder
	thunkIR.WriteString(xm.StringCat("define internal void @", thunk, "(ptr %pack) {\nentry:\n"))
	thunkIR.WriteString(callIR.String())
	thunkIR.WriteString("  call void @free(ptr %pack)\n  ret void\n}\n")
	g.bodies = append(g.bodies, thunkIR.String())
	c.emit(xm.StringCat("  call void @xm_go_spawn(ptr @", thunk, ", ptr ", pack, ")"))
}

func (g *gen) allocNamed(name string, t *types.Type) *slot {
	c := g.curFn
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	if isRefType(t) {
		c.emit(xm.StringCat("  store ptr null, ptr ", ptr))
	}
	s := &slot{name: name, ptr: ptr, t: t}
	c.names[name] = s
	return s
}

func (g *gen) storeSlotVal(sl *slot, val string, t *types.Type) {
	c := g.curFn
	if sl == nil {
		return
	}
	if isRefType(t) || isRefType(sl.t) {
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
		old := c.temp()
		c.emit(xm.StringCat("  ", old, " = load ptr, ptr ", sl.ptr))
		c.emit(xm.StringCat("  store ptr ", val, ", ptr ", sl.ptr))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", old, ")"))
		return
	}
	lt := g.llType(sl.t)
	c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", sl.ptr))
}

func (g *gen) emitAssignTo(dst ast.Expr, val string, t *types.Type) {
	addr, at, _ := g.lvalue(dst)
	if addr == "" {
		if id, ok := dst.(*ast.Ident); ok {
			if sl := g.lookupSlot(id.Name); sl != nil {
				g.storeSlotVal(sl, val, t)
			}
		}
		return
	}
	if at == nil {
		at = t
	}
	val = g.convert(val, t, at, dst)
	g.storeSlotVal(&slot{ptr: addr, t: at}, val, at)
}

func (g *gen) emitSelect(s *ast.SelectStmt) {
	c := g.curFn
	n := 0
	hasDef := false
	for _, cs := range s.Cases {
		if cs.Default {
			hasDef = true
		} else {
			n++
		}
	}
	if n == 0 {
		if hasDef {
			for _, cs := range s.Cases {
				if cs.Default {
					for _, st := range cs.Body {
						g.stmt(st)
					}
				}
			}
			return
		}
		c.emit("  call void @xm_chan_select_park()")
		return
	}
	chans := c.temp()
	ops := c.temp()
	vals := c.temp()
	oks := c.temp()
	c.emit(xm.StringCat("  ", chans, " = alloca [", xm.I(n), " x ptr]"))
	c.emit(xm.StringCat("  ", ops, " = alloca [", xm.I(n), " x i64]"))
	c.emit(xm.StringCat("  ", vals, " = alloca [", xm.I(n), " x ptr]"))
	c.emit(xm.StringCat("  ", oks, " = alloca [", xm.I(n), " x i64]"))
	idx := 0
	slots := make([]string, n)
	elemTs := make([]*types.Type, n)
	caseOf := make([]int, n)
	for ci, cs := range s.Cases {
		if cs.Default {
			continue
		}
		ch, _ := g.expr(cs.Chan)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = getelementptr inbounds [", xm.I(n), " x ptr], ptr ", chans, ", i64 0, i64 ", xm.I(idx)))
		c.emit(xm.StringCat("  store ptr ", ch, ", ptr ", p))
		opv := "0"
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca [16 x i8], align 8"))
		slots[idx] = slot
		elemT := types.Unknown
		if ct := g.typeOf(cs.Chan); ct != nil && ct.Elem != nil {
			elemT = ct.Elem
		}
		elemTs[idx] = elemT
		if cs.Send {
			opv = "1"
			v, vt := g.expr(cs.Value)
			v = g.convert(v, vt, elemT, cs.Value)
			g.storeChanSlot(slot, v, elemT)
		}
		opP := c.temp()
		c.emit(xm.StringCat("  ", opP, " = getelementptr inbounds [", xm.I(n), " x i64], ptr ", ops, ", i64 0, i64 ", xm.I(idx)))
		c.emit(xm.StringCat("  store i64 ", opv, ", ptr ", opP))
		vp := c.temp()
		c.emit(xm.StringCat("  ", vp, " = getelementptr inbounds [", xm.I(n), " x ptr], ptr ", vals, ", i64 0, i64 ", xm.I(idx)))
		c.emit(xm.StringCat("  store ptr ", slot, ", ptr ", vp))
		caseOf[idx] = ci
		idx++
	}
	hd := "0"
	if hasDef {
		hd = "1"
	}
	chosen := c.temp()
	c.emit(xm.StringCat("  ", chosen, " = call i64 @xm_chan_select(i64 ", xm.I(n), ", ptr ", chans, ", ptr ", ops, ", ptr ", vals, ", ptr ", oks, ", i64 ", hd, ")"))
	endL := c.label("sel_end")
	defL := c.label("sel_def")
	next := defL
	if !hasDef {
		next = endL
	}
	isDef := c.temp()
	c.emit(xm.StringCat("  ", isDef, " = icmp slt i64 ", chosen, ", 0"))
	bodyStart := c.label("sel_body")
	c.emit(xm.StringCat("  br i1 ", isDef, ", label %", next, ", label %", bodyStart))
	c.emit(xm.StringCat(bodyStart, ":"))
	c.terminated = false
	for i := 0; i < n; i++ {
		hit := c.label("sel_case")
		cont := c.label("sel_next")
		eq := c.temp()
		c.emit(xm.StringCat("  ", eq, " = icmp eq i64 ", chosen, ", ", xm.I(i)))
		c.emit(xm.StringCat("  br i1 ", eq, ", label %", hit, ", label %", cont))
		c.emit(xm.StringCat(hit, ":"))
		c.terminated = false
		cs := s.Cases[caseOf[i]]
		if !cs.Send {
			val := g.loadChanSlot(slots[i], elemTs[i])
			if cs.Decl && len(cs.Names) > 0 {
				sl := g.allocNamed(cs.Names[0], elemTs[i])
				g.storeSlotVal(sl, val, elemTs[i])
				if cs.CommaOk && len(cs.Names) > 1 {
					okp := c.temp()
					c.emit(xm.StringCat("  ", okp, " = getelementptr inbounds [", xm.I(n), " x i64], ptr ", oks, ", i64 0, i64 ", xm.I(i)))
					okv := c.temp()
					c.emit(xm.StringCat("  ", okv, " = load i64, ptr ", okp))
					oksl := g.allocNamed(cs.Names[1], types.Bool)
					g.storeSlotVal(oksl, g.i64Bool(okv), types.Bool)
				}
			} else if cs.Value != nil {
				g.emitAssignTo(cs.Value, val, elemTs[i])
			}
			g.dropTmp(val, elemTs[i])
		}
		for _, st := range cs.Body {
			g.stmt(st)
		}
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", endL))
		}
		c.emit(xm.StringCat(cont, ":"))
		c.terminated = false
	}
	c.emit(xm.StringCat("  br label %", endL))
	if hasDef {
		c.emit(xm.StringCat(defL, ":"))
		c.terminated = false
		for _, cs := range s.Cases {
			if cs.Default {
				for _, st := range cs.Body {
					g.stmt(st)
				}
			}
		}
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", endL))
		}
	}
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) emitStringMethod(x *ast.CallExpr, recv, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	dropRecv := func() { g.dropRef(recv) }
	i32of := func(r string) string { return g.truncI32(r) }
	switch name {
	case "length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_len(ptr ", recv, ")"))
		dropRecv()
		return i32of(r), types.I32
	case "byte_length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_byte_len(ptr ", recv, ")"))
		dropRecv()
		return i32of(r), types.I32
	case "at", "char_at":
		iv := g.i64Arg(x, 0, "0")
		r := c.temp()
		fn := "xm_str_at"
		if name == "char_at" {
			fn = "xm_str_char_at_str"
		}
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ", i64 ", iv, ")"))
		dropRecv()
		return r, types.String
	case "char_code_at", "code_point_at":
		iv := g.i64Arg(x, 0, "0")
		r := c.temp()
		fn := "xm_str_char_code_at"
		if name == "code_point_at" {
			fn = "xm_str_code_point_at"
		}
		c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "(ptr ", recv, ", i64 ", iv, ")"))
		dropRecv()
		return i32of(r), types.I32
	case "concat":
		acc := recv
		for i := range x.Args {
			part := g.strCallArg(x, i, "null")
			n := c.temp()
			c.emit(xm.StringCat("  ", n, " = call ptr @xm_str_concat(ptr ", acc, ", ptr ", part, ")"))
			g.dropRef(part)
			if acc != recv {
				g.dropRef(acc)
			}
			acc = n
		}
		dropRecv()
		return acc, types.String
	case "includes":
		sub := g.strCallArg(x, 0, "null")
		from := g.i64Arg(x, 1, "0")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_includes(ptr ", recv, ", ptr ", sub, ", i64 ", from, ")"))
		g.dropRef(sub)
		dropRecv()
		return g.i64Bool(r), types.Bool
	case "starts_with":
		sub := g.strCallArg(x, 0, "null")
		from := g.i64Arg(x, 1, "0")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_starts_with_at(ptr ", recv, ", ptr ", sub, ", i64 ", from, ")"))
		g.dropRef(sub)
		dropRecv()
		return g.i64Bool(r), types.Bool
	case "ends_with":
		sub := g.strCallArg(x, 0, "null")
		end := "-1"
		if len(x.Args) >= 2 {
			end = g.i64Arg(x, 1, "-1")
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_ends_with_at(ptr ", recv, ", ptr ", sub, ", i64 ", end, ")"))
		g.dropRef(sub)
		dropRecv()
		return g.i64Bool(r), types.Bool
	case "index_of":
		sub := g.strCallArg(x, 0, "null")
		from := g.i64Arg(x, 1, "0")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_index_of_from(ptr ", recv, ", ptr ", sub, ", i64 ", from, ")"))
		g.dropRef(sub)
		dropRecv()
		return i32of(r), types.I32
	case "last_index_of":
		sub := g.strCallArg(x, 0, "null")
		from := "-1"
		if len(x.Args) >= 2 {
			from = g.i64Arg(x, 1, "-1")
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_last_index_of(ptr ", recv, ", ptr ", sub, ", i64 ", from, ")"))
		g.dropRef(sub)
		dropRecv()
		return i32of(r), types.I32
	case "locale_compare":
		other := g.strCallArg(x, 0, "null")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_locale_compare(ptr ", recv, ", ptr ", other, ")"))
		g.dropRef(other)
		dropRecv()
		return i32of(r), types.I32
	case "normalize":
		form := g.strCallArg(x, 0, g.stringGlobal("NFC"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_normalize(ptr ", recv, ", ptr ", form, ")"))
		if len(x.Args) == 0 {
			g.dropRef(form)
		} else {
			g.dropRef(form)
		}
		dropRecv()
		return r, types.String
	case "pad_start", "pad_end":
		n := g.i64Arg(x, 0, "0")
		pad := g.strCallArg(x, 1, g.stringGlobal(" "))
		r := c.temp()
		fn := "xm_str_pad_start"
		if name == "pad_end" {
			fn = "xm_str_pad_end"
		}
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ", i64 ", n, ", ptr ", pad, ")"))
		g.dropRef(pad)
		dropRecv()
		return r, types.String
	case "repeat":
		n := g.i64Arg(x, 0, "0")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_repeat(ptr ", recv, ", i64 ", n, ")"))
		dropRecv()
		return r, types.String
	case "replace", "replace_all":
		oldv := g.strCallArg(x, 0, "null")
		newv := g.strCallArg(x, 1, "null")
		r := c.temp()
		fn := "xm_str_replace"
		if name == "replace_all" {
			fn = "xm_str_replace_all"
		}
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ", ptr ", oldv, ", ptr ", newv, ")"))
		g.dropRef(oldv)
		g.dropRef(newv)
		dropRecv()
		return r, types.String
	case "slice":
		start := g.i64Arg(x, 0, "0")
		hasEnd := "0"
		end := "0"
		if len(x.Args) >= 2 {
			hasEnd = "1"
			end = g.i64Arg(x, 1, "0")
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_slice(ptr ", recv, ", i64 ", start, ", i64 ", end, ", i64 ", hasEnd, ")"))
		dropRecv()
		return r, types.String
	case "substring":
		start := g.i64Arg(x, 0, "0")
		end := "-1"
		if len(x.Args) >= 2 {
			end = g.i64Arg(x, 1, "-1")
		} else {
			rlen := c.temp()
			c.emit(xm.StringCat("  ", rlen, " = call i64 @xm_str_len(ptr ", recv, ")"))
			end = rlen
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_substring(ptr ", recv, ", i64 ", start, ", i64 ", end, ")"))
		dropRecv()
		return r, types.String
	case "split":
		sep := g.strCallArg(x, 0, "null")
		limit := "-1"
		if len(x.Args) >= 2 {
			limit = g.i64Arg(x, 1, "-1")
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_split_limit(ptr ", recv, ", ptr ", sep, ", i64 ", limit, ")"))
		g.dropRef(sep)
		dropRecv()
		return r, types.Vector(types.String)
	case "to_lower_case", "to_locale_lower_case":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_to_lower_case(ptr ", recv, ")"))
		dropRecv()
		return r, types.String
	case "to_upper_case", "to_locale_upper_case":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_to_upper_case(ptr ", recv, ")"))
		dropRecv()
		return r, types.String
	case "trim", "trim_start", "trim_end":
		fn := "xm_str_trim"
		if name == "trim_start" {
			fn = "xm_str_trim_start"
		} else if name == "trim_end" {
			fn = "xm_str_trim_end"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ")"))
		dropRecv()
		return r, types.String
	case "to_well_formed":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_to_well_formed(ptr ", recv, ")"))
		dropRecv()
		return r, types.String
	case "to_string", "value_of":
		return recv, types.String
	case "is_well_formed":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_is_well_formed(ptr ", recv, ")"))
		dropRecv()
		return g.i64Bool(r), types.Bool
	case "is_empty":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_str_len(ptr ", recv, ")"))
		dropRecv()
		return func() string {
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp eq i64 ", r, ", 0"))
			return b
		}(), types.Bool
	}
	dropRecv()
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) intVecFromArgs(x *ast.CallExpr) string {
	c := g.curFn
	vec := c.temp()
	c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 0)"))
	for i := range x.Args {
		v := g.i64Arg(x, i, "0")
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = alloca i64"))
		c.emit(xm.StringCat("  store i64 ", v, ", ptr ", slot))
		c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
	}
	return vec
}

func (g *gen) emitStringStatic(x *ast.CallExpr, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	switch name {
	case "from_char_code":
		vec := g.intVecFromArgs(x)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_char_code(ptr ", vec, ")"))
		g.dropRef(vec)
		return r, types.String
	case "from_code_point":
		vec := g.intVecFromArgs(x)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_from_code_points(ptr ", vec, ")"))
		g.dropRef(vec)
		return r, types.String
	case "raw":
		parts := "null"
		if len(x.Args) >= 1 {
			pv, pt := g.expr(x.Args[0].Value)
			parts = g.convert(pv, pt, types.Vector(types.String), x.Args[0].Value)
		}
		subs := c.temp()
		c.emit(xm.StringCat("  ", subs, " = call ptr @xm_vec_new(i64 8, i64 1)"))
		c.emit(xm.StringCat("  call void @xm_vec_set_tid(ptr ", subs, ", i64 16)"))
		for i := 1; i < len(x.Args); i++ {
			sv, st := g.expr(x.Args[i].Value)
			str := g.toStringValue(sv, st)
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", str, ", ptr ", slot))
			c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", subs, ", ptr ", slot, ")"))
			g.dropRef(str)
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_str_raw(ptr ", parts, ", ptr ", subs, ")"))
		if parts != "null" {
			g.dropRef(parts)
		}
		g.dropRef(subs)
		return r, types.String
	}
	return "null", resT
}

func (g *gen) emitBufferMethod(x *ast.CallExpr, recv, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	drop := func() { g.dropRef(recv) }
	switch name {
	case "length", "byte_length":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_len(ptr ", recv, ")"))
		drop()
		return g.truncI32(r), types.I32
	case "byte_offset":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_byte_offset(ptr ", recv, ")"))
		drop()
		return g.truncI32(r), types.I32
	case "at":
		iv := g.i64Arg(x, 0, "0")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_at(ptr ", recv, ", i64 ", iv, ")"))
		drop()
		tr := c.temp()
		c.emit(xm.StringCat("  ", tr, " = trunc i64 ", r, " to i8"))
		return tr, types.Byte
	case "equals":
		o, _ := g.expr(x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_equals(ptr ", recv, ", ptr ", o, ")"))
		g.dropRef(o)
		drop()
		return g.i64Bool(r), types.Bool
	case "compare":
		o, _ := g.expr(x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_compare(ptr ", recv, ", ptr ", o, ")"))
		g.dropRef(o)
		drop()
		return g.truncI32(r), types.I32
	case "copy":
		dst, _ := g.expr(x.Args[0].Value)
		ts := g.i64Arg(x, 1, "0")
		ss := g.i64Arg(x, 2, "0")
		se := "-1"
		if len(x.Args) >= 4 {
			se = g.i64Arg(x, 3, "-1")
		} else {
			ln := c.temp()
			c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", recv, ")"))
			se = ln
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_copy(ptr ", recv, ", ptr ", dst, ", i64 ", ts, ", i64 ", ss, ", i64 ", se, ")"))
		g.dropRef(dst)
		drop()
		return g.truncI32(r), types.I32
	case "fill":
		if len(x.Args) == 0 {
			drop()
			return recv, types.Buffer
		}
		v, vt := g.expr(x.Args[0].Value)
		off := g.i64Arg(x, 1, "0")
		end := "-1"
		if len(x.Args) >= 3 && vt != nil && vt.Kind != types.KindString {
			end = g.i64Arg(x, 2, "-1")
		}
		if vt != nil && vt.Kind == types.KindString {
			enc := g.strCallArg(x, 2, g.utf8Enc())
			if len(x.Args) >= 3 {
				// fill(string, encoding) uses arg 2 as encoding; offset stays 0 unless 4 args
			}
			endv := c.temp()
			c.emit(xm.StringCat("  ", endv, " = call i64 @xm_buf_len(ptr ", recv, ")"))
			c.emit(xm.StringCat("  call ptr @xm_buf_fill_str(ptr ", recv, ", ptr ", v, ", i64 ", off, ", i64 ", endv, ", ptr ", enc, ")"))
			g.dropRef(v)
			if len(x.Args) < 3 {
				g.dropRef(enc)
			} else {
				g.dropRef(enc)
			}
		} else {
			fv := g.toI64(v, vt)
			endv := end
			if end == "-1" {
				ln := c.temp()
				c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", recv, ")"))
				endv = ln
			}
			c.emit(xm.StringCat("  call void @xm_buf_fill_byte(ptr ", recv, ", i64 ", fv, ", i64 ", off, ", i64 ", endv, ")"))
		}
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", recv, ")"))
		drop()
		return recv, types.Buffer
	case "includes", "index_of", "last_index_of":
		last := "0"
		if name == "last_index_of" {
			last = "1"
		}
		v, vt := g.expr(x.Args[0].Value)
		startDef := "0"
		if name == "last_index_of" {
			startDef = "-1"
		}
		start := startDef
		if len(x.Args) >= 2 {
			start = g.i64Arg(x, 1, startDef)
		}
		r := c.temp()
		if vt != nil && vt.Kind == types.KindBuffer {
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_index_of_buf(ptr ", recv, ", ptr ", v, ", i64 ", start, ", i64 -1, i32 ", last, ")"))
			g.dropRef(v)
		} else if vt != nil && vt.Kind == types.KindString {
			enc := g.strCallArg(x, 2, g.utf8Enc())
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_index_of_str(ptr ", recv, ", ptr ", v, ", i64 ", start, ", i64 -1, ptr ", enc, ", i32 ", last, ")"))
			g.dropRef(v)
			g.dropRef(enc)
		} else {
			bv := g.toI64(v, vt)
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_index_of_byte(ptr ", recv, ", i64 ", bv, ", i64 ", start, ", i64 -1, i32 ", last, ")"))
		}
		drop()
		if name == "includes" {
			b := c.temp()
			c.emit(xm.StringCat("  ", b, " = icmp sge i64 ", r, ", 0"))
			return b, types.Bool
		}
		return g.truncI32(r), types.I32
	case "subarray":
		start := g.i64Arg(x, 0, "0")
		end := "-1"
		if len(x.Args) >= 2 {
			end = g.i64Arg(x, 1, "-1")
		} else {
			ln := c.temp()
			c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", recv, ")"))
			end = ln
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_subarray(ptr ", recv, ", i64 ", start, ", i64 ", end, ")"))
		drop()
		return r, types.Buffer
	case "reverse", "swap16", "swap32", "swap64":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_", name, "(ptr ", recv, ")"))
		drop()
		return r, types.Buffer
	case "to_string":
		enc := g.strCallArg(x, 0, g.utf8Enc())
		start := g.i64Arg(x, 1, "0")
		end := "-1"
		if len(x.Args) >= 3 {
			end = g.i64Arg(x, 2, "-1")
		} else {
			ln := c.temp()
			c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", recv, ")"))
			end = ln
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_to_string(ptr ", recv, ", ptr ", enc, ", i64 ", start, ", i64 ", end, ")"))
		g.dropRef(enc)
		drop()
		return r, types.String
	case "to_json":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_to_json(ptr ", recv, ")"))
		drop()
		return r, types.String
	case "write":
		text := g.strCallArg(x, 0, "null")
		off := "0"
		length := "-1"
		enc := g.utf8Enc()
		if len(x.Args) >= 2 {
			t1 := g.typeOf(x.Args[1].Value)
			if t1 != nil && t1.Kind == types.KindString {
				enc = g.strCallArg(x, 1, enc)
			} else {
				off = g.i64Arg(x, 1, "0")
			}
		}
		if len(x.Args) >= 3 {
			t2 := g.typeOf(x.Args[2].Value)
			if t2 != nil && t2.Kind == types.KindString {
				enc = g.strCallArg(x, 2, enc)
			} else {
				length = g.i64Arg(x, 2, "-1")
				if len(x.Args) >= 4 {
					enc = g.strCallArg(x, 3, enc)
				}
			}
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_write(ptr ", recv, ", ptr ", text, ", i64 ", off, ", i64 ", length, ", ptr ", enc, ")"))
		g.dropRef(text)
		g.dropRef(enc)
		drop()
		return g.truncI32(r), types.I32
	case "utf8_slice", "hex_slice", "latin1_slice", "ascii_slice", "base64_slice", "base64url_slice", "ucs2_slice":
		encName := strings.TrimSuffix(name, "_slice")
		if encName == "utf8" {
			encName = "utf8"
		}
		enc := g.stringGlobal(encName)
		start := g.i64Arg(x, 0, "0")
		end := "-1"
		if len(x.Args) >= 2 {
			end = g.i64Arg(x, 1, "-1")
		} else {
			ln := c.temp()
			c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", recv, ")"))
			end = ln
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_slice_enc(ptr ", recv, ", ptr ", enc, ", i64 ", start, ", i64 ", end, ")"))
		g.dropRef(enc)
		drop()
		return r, types.String
	case "set":
		off := g.i64Arg(x, 1, "0")
		src, st := g.expr(x.Args[0].Value)
		if st != nil && st.Kind == types.KindBuffer {
			c.emit(xm.StringCat("  call void @xm_buf_set_buf(ptr ", recv, ", ptr ", src, ", i64 ", off, ")"))
		} else {
			c.emit(xm.StringCat("  call void @xm_buf_set_vec(ptr ", recv, ", ptr ", src, ", i64 ", off, ")"))
		}
		g.dropRef(src)
		drop()
		return "", types.Void
	}
	if strings.HasPrefix(name, "read_") {
		return g.emitBufferRead(x, recv, name)
	}
	if strings.HasPrefix(name, "write_") {
		return g.emitBufferWrite(x, recv, name)
	}
	if strings.HasSuffix(name, "_write") {
		text := g.strCallArg(x, 0, "null")
		off := g.i64Arg(x, 1, "0")
		length := "-1"
		if len(x.Args) >= 3 {
			length = g.i64Arg(x, 2, "-1")
		}
		encName := strings.TrimSuffix(name, "_write")
		enc := g.stringGlobal(encName)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_write(ptr ", recv, ", ptr ", text, ", i64 ", off, ", i64 ", length, ", ptr ", enc, ")"))
		g.dropRef(text)
		g.dropRef(enc)
		drop()
		return g.truncI32(r), types.I32
	}
	drop()
	return zeroLL(g.llType(resT)), resT
}

func (g *gen) emitBufferRead(x *ast.CallExpr, recv, name string) (string, *types.Type) {
	c := g.curFn
	off := g.i64Arg(x, 0, "0")
	var r string
	resT := types.I32
	switch name {
	case "read_int8":
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_int(ptr ", recv, ", i64 ", off, ", i64 1, i32 0)"))
	case "read_uint8":
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_uint(ptr ", recv, ", i64 ", off, ", i64 1, i32 0)"))
	case "read_int16_be", "read_int16_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_int(ptr ", recv, ", i64 ", off, ", i64 2, i32 ", le, ")"))
	case "read_uint16_be", "read_uint16_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_uint(ptr ", recv, ", i64 ", off, ", i64 2, i32 ", le, ")"))
	case "read_int32_be", "read_int32_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_int(ptr ", recv, ", i64 ", off, ", i64 4, i32 ", le, ")"))
	case "read_uint32_be", "read_uint32_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_uint(ptr ", recv, ", i64 ", off, ", i64 4, i32 ", le, ")"))
		resT = types.U32
	case "read_int64_be", "read_int64_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_int(ptr ", recv, ", i64 ", off, ", i64 8, i32 ", le, ")"))
		resT = types.I64
	case "read_uint64_be", "read_uint64_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_uint(ptr ", recv, ", i64 ", off, ", i64 8, i32 ", le, ")"))
		resT = types.U64
	case "read_int_be", "read_int_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		n := g.i64Arg(x, 1, "1")
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_int(ptr ", recv, ", i64 ", off, ", i64 ", n, ", i32 ", le, ")"))
		resT = types.I64
	case "read_uint_be", "read_uint_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		n := g.i64Arg(x, 1, "1")
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_read_uint(ptr ", recv, ", i64 ", off, ", i64 ", n, ", i32 ", le, ")"))
		resT = types.U64
	case "read_float_be", "read_float_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call double @xm_buf_read_f32(ptr ", recv, ", i64 ", off, ", i32 ", le, ")"))
		g.dropRef(recv)
		return r, types.F64
	case "read_double_be", "read_double_le":
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		r = c.temp()
		c.emit(xm.StringCat("  ", r, " = call double @xm_buf_read_f64(ptr ", recv, ", i64 ", off, ", i32 ", le, ")"))
		g.dropRef(recv)
		return r, types.F64
	}
	g.dropRef(recv)
	if resT == types.I32 || resT == types.U32 {
		if resT == types.U32 {
			tr := c.temp()
			c.emit(xm.StringCat("  ", tr, " = trunc i64 ", r, " to i32"))
			return tr, types.U32
		}
		return g.truncI32(r), types.I32
	}
	return r, resT
}

func (g *gen) emitBufferWrite(x *ast.CallExpr, recv, name string) (string, *types.Type) {
	c := g.curFn
	val, vt := g.expr(x.Args[0].Value)
	off := g.i64Arg(x, 1, "0")
	r := c.temp()
	switch {
	case strings.HasPrefix(name, "write_float"):
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		fv := g.convert(val, vt, types.F64, x.Args[0].Value)
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_write_f32(ptr ", recv, ", double ", fv, ", i64 ", off, ", i32 ", le, ")"))
	case strings.HasPrefix(name, "write_double"):
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		fv := g.convert(val, vt, types.F64, x.Args[0].Value)
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_write_f64(ptr ", recv, ", double ", fv, ", i64 ", off, ", i32 ", le, ")"))
	default:
		le := "0"
		if strings.HasSuffix(name, "_le") {
			le = "1"
		}
		n := "1"
		switch {
		case strings.Contains(name, "16"):
			n = "2"
		case strings.Contains(name, "32"):
			n = "4"
		case strings.Contains(name, "64"):
			n = "8"
		case name == "write_int_be" || name == "write_int_le" || name == "write_uint_be" || name == "write_uint_le":
			n = g.i64Arg(x, 2, "1")
			off = g.i64Arg(x, 1, "0")
		}
		iv := g.toI64(g.convert(val, vt, types.I64, x.Args[0].Value), types.I64)
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_write_uint(ptr ", recv, ", i64 ", iv, ", i64 ", off, ", i64 ", n, ", i32 ", le, ")"))
	}
	g.dropRef(recv)
	return g.truncI32(r), types.I32
}

func (g *gen) emitBufferStatic(x *ast.CallExpr, name string, resT *types.Type) (string, *types.Type) {
	c := g.curFn
	switch name {
	case "alloc":
		sz := g.i64Arg(x, 0, "0")
		if len(x.Args) >= 2 {
			v, vt := g.expr(x.Args[1].Value)
			if vt != nil && vt.Kind == types.KindString {
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_alloc(i64 ", sz, ")"))
				enc := g.strCallArg(x, 2, g.utf8Enc())
				ln := c.temp()
				c.emit(xm.StringCat("  ", ln, " = call i64 @xm_buf_len(ptr ", r, ")"))
				c.emit(xm.StringCat("  call ptr @xm_buf_fill_str(ptr ", r, ", ptr ", v, ", i64 0, i64 ", ln, ", ptr ", enc, ")"))
				g.dropRef(v)
				g.dropRef(enc)
				return r, types.Buffer
			}
			fv := g.toI64(v, vt)
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_alloc_fill_byte(i64 ", sz, ", i64 ", fv, ")"))
			return r, types.Buffer
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_alloc(i64 ", sz, ")"))
		return r, types.Buffer
	case "alloc_unsafe", "alloc_unsafe_slow":
		sz := g.i64Arg(x, 0, "0")
		al := g.i64Arg(x, 1, "0")
		fn := "xm_buf_alloc_unsafe"
		if name == "alloc_unsafe_slow" {
			fn = "xm_buf_alloc_unsafe_slow"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(i64 ", sz, ", i64 ", al, ")"))
		return r, types.Buffer
	case "from":
		if len(x.Args) == 0 {
			return "null", types.Buffer
		}
		v, vt := g.expr(x.Args[0].Value)
		if vt != nil && vt.Kind == types.KindBuffer {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_from_buf(ptr ", v, ")"))
			g.dropRef(v)
			return r, types.Buffer
		}
		if vt != nil && (vt.Kind == types.KindVector || vt.Kind == types.KindArray) {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_from_vec_i32(ptr ", v, ")"))
			g.dropRef(v)
			return r, types.Buffer
		}
		enc := g.strCallArg(x, 1, g.utf8Enc())
		sv := g.convert(v, vt, types.String, x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_from_string(ptr ", sv, ", ptr ", enc, ")"))
		g.dropRef(sv)
		g.dropRef(enc)
		return r, types.Buffer
	case "concat":
		list, _ := g.expr(x.Args[0].Value)
		total := "-1"
		if len(x.Args) >= 2 {
			total = g.i64Arg(x, 1, "-1")
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_concat(ptr ", list, ", i64 ", total, ")"))
		g.dropRef(list)
		return r, types.Buffer
	case "compare":
		a, _ := g.expr(x.Args[0].Value)
		b, _ := g.expr(x.Args[1].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_compare(ptr ", a, ", ptr ", b, ")"))
		g.dropRef(a)
		g.dropRef(b)
		return g.truncI32(r), types.I32
	case "byte_length":
		v, vt := g.expr(x.Args[0].Value)
		r := c.temp()
		if vt != nil && vt.Kind == types.KindBuffer {
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_len(ptr ", v, ")"))
			g.dropRef(v)
		} else {
			enc := g.strCallArg(x, 1, g.utf8Enc())
			c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_byte_length_str(ptr ", v, ", ptr ", enc, ")"))
			g.dropRef(v)
			g.dropRef(enc)
		}
		return g.truncI32(r), types.I32
	case "string_length":
		b, _ := g.expr(x.Args[0].Value)
		enc := g.strCallArg(x, 1, g.utf8Enc())
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_string_length(ptr ", b, ", ptr ", enc, ")"))
		g.dropRef(b)
		g.dropRef(enc)
		return g.truncI32(r), types.I32
	case "is_encoding":
		enc, _ := g.expr(x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_is_encoding(ptr ", enc, ")"))
		g.dropRef(enc)
		return g.i64Bool(r), types.Bool
	case "is_ascii", "is_utf8":
		b, _ := g.expr(x.Args[0].Value)
		fn := "xm_buf_is_ascii"
		if name == "is_utf8" {
			fn = "xm_buf_is_utf8"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "(ptr ", b, ")"))
		g.dropRef(b)
		return g.i64Bool(r), types.Bool
	case "is_latin1":
		s, _ := g.expr(x.Args[0].Value)
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_is_latin1_str(ptr ", s, ")"))
		g.dropRef(s)
		return g.i64Bool(r), types.Bool
	case "is_buffer":
		v, vt := g.expr(x.Args[0].Value)
		if vt != nil && vt.Kind == types.KindBuffer {
			g.dropRef(v)
			return "true", types.Bool
		}
		box := g.boxValue(v, vt)
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_box_get_ref(ptr ", box, ", i64 28)"))
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_buf_is_buffer(ptr ", p, ")"))
		g.dropRef(box)
		g.dropTmp(v, vt)
		return g.i64Bool(r), types.Bool
	case "atob", "btoa":
		s, _ := g.expr(x.Args[0].Value)
		fn := "xm_buf_atob"
		if name == "btoa" {
			fn = "xm_buf_btoa"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", s, ")"))
		g.dropRef(s)
		return r, types.String
	case "transcode":
		src, _ := g.expr(x.Args[0].Value)
		from := g.strCallArg(x, 1, "null")
		to := g.strCallArg(x, 2, "null")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_transcode(ptr ", src, ", ptr ", from, ", ptr ", to, ")"))
		g.dropRef(src)
		g.dropRef(from)
		g.dropRef(to)
		return r, types.Buffer
	case "copy_bytes_from":
		view, _ := g.expr(x.Args[0].Value)
		off := g.i64Arg(x, 1, "0")
		ln := g.i64Arg(x, 2, "-1")
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_buf_copy_bytes_from(ptr ", view, ", i64 ", off, ", i64 ", ln, ")"))
		g.dropRef(view)
		return r, types.Buffer
	case "pool_size", "max_length", "inspect_max_bytes", "max_string_length":
		fn := "xm_buf_pool_size_get"
		if name == "max_length" || name == "max_string_length" {
			fn = "xm_buf_max_length_get"
		} else if name == "inspect_max_bytes" {
			fn = "xm_buf_inspect_max_get"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "()"))
		return g.truncI32(r), types.I32
	}
	return "null", resT
}
