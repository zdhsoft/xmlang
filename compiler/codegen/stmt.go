package codegen

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// fnCtx tracks per-function IR state.
type fnCtx struct {
	g      *gen
	name   string
	retLL  string
	retT   *types.Type
	lines  []string
	n      int
	locals map[*checker.VarInfo]*slot
	names  map[string]*slot
	params map[string]*slot
	this   string
	// block/loop targets
	continueTo []string
	ctrl       []ctrlScope
	terminated bool
	dropped    map[string]bool
}

// ctrlScope records a control-flow target for break/out lowering.
//
//   - kind "block": an ordinary `{ ... }` (or labeled) block; break and out
//     both exit it.
//   - kind "loop": a loop; break exits it, continue uses continueTo.
//   - kind "switch": a switch; break and out exit it.
//   - kind "loop_body": the implicit body block of a loop; only out targets it
//     (to skip the rest of the current iteration); break skips it so it hits
//     the enclosing loop.
type ctrlScope struct {
	kind   string
	label  string
	breakL string
	outL   string
}

type slot struct {
	name string
	ptr  string
	t    *types.Type
}

func (g *gen) newFn(name, params string, ptypes []*types.Type, ret *types.Type) *fnCtx {
	rt := "void"
	if ret != nil {
		rt = g.llType(ret)
	}
	c := &fnCtx{
		g:       g,
		name:    name,
		retLL:   rt,
		retT:    ret,
		locals:  map[*checker.VarInfo]*slot{},
		names:   map[string]*slot{},
		params:  map[string]*slot{},
		dropped: map[string]bool{},
	}
	link := "internal "
	if name == "main" {
		link = ""
	}
	c.lines = append(c.lines, xm.StringCat("define ", link, rt, " @", name, "(", params, ") {"))
	c.lines = append(c.lines, "entry:")
	if params != "" {
		// Allocate stack slots for incoming args.
		parts := strings.Split(params, ",")
		idx := 0
		for _, p := range parts {
			p = xm.Trim(p)
			fields := strings.Fields(p)
			if len(fields) != 2 {
				continue
			}
			lt, pn := fields[0], fields[1]
			slotName := xm.StringCat("%slot_arg", xm.I(idx))
			c.lines = append(c.lines, xm.StringCat("  ", slotName, " = alloca ", lt))
			c.lines = append(c.lines, xm.StringCat("  store ", lt, " ", pn, ", ptr ", slotName))
			if idx < len(ptypes) {
				c.params[pn] = &slot{name: pn, ptr: slotName, t: ptypes[idx]}
			}
			idx++
		}
	}
	return c
}

func (c *fnCtx) terminatedCheck() bool {
	if len(c.lines) == 0 {
		return false
	}
	last := xm.Trim(c.lines[len(c.lines)-1])
	return strings.HasPrefix(last, "ret ") || last == "unreachable" || strings.HasPrefix(last, "br ") || strings.HasPrefix(last, "switch ") || strings.HasPrefix(last, "call void @llvm.trap")
}

func (c *fnCtx) temp() string {
	c.n++
	return xm.StringCat("%t", xm.I(c.n))
}

func (c *fnCtx) label(prefix string) string {
	c.n++
	return xm.StringCat(prefix, "_", xm.I(c.n))
}

func (c *fnCtx) emit(line string) {
	c.lines = append(c.lines, line)
}

func (c *fnCtx) alloca(name string, t *types.Type) string {
	lt := c.g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.lines = append(c.lines, xm.StringCat("  ", ptr, " = alloca ", lt))
	_ = name
	return ptr
}

func (c *fnCtx) newSlot(vi *checker.VarInfo) *slot {
	lt := c.g.llType(vi.Type)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.lines = append(c.lines, xm.StringCat("  ", ptr, " = alloca ", lt))
	s := &slot{ptr: ptr, t: vi.Type}
	c.locals[vi] = s
	return s
}

func (c *fnCtx) build() string {
	var b strings.Builder
	for _, l := range c.lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if !c.terminated {
		b.WriteString(c.g.defaultRet())
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.String()
}

func (g *gen) defaultRet() string {
	if c := g.curFn; c != nil && c.retLL != "void" {
		return xm.StringCat("  ret ", c.retLL, " ", zeroLL(c.retLL))
	}
	return "  ret void"
}

// ---------------------------------------------------------------------------
// Function body generation
// ---------------------------------------------------------------------------

func (g *gen) emitFunctionBodies() {
	seen := map[*checker.FuncInfo]bool{}
	for _, fn := range g.info.AllFuncs {
		if fn == nil || fn.Decl == nil || fn.Decl.Body == nil || fn.Decl.Extern || fn.IsForward {
			continue
		}
		if seen[fn] {
			continue
		}
		seen[fn] = true
		if len(fn.Decl.TypeParams) > 0 {
			continue
		}
		g.emitFunction(fn)
	}
}

func (g *gen) emitFunction(fn *checker.FuncInfo) {
	name := g.funcName(fn)
	params, ptypes := g.paramSignature(fn)
	saved := g.curFn
	c := g.newFn(name, params, ptypes, fn.Result)
	g.curFn = c
	argIdx := 0
	if fn.Receiver != nil && !fn.IsStatic {
		argSlot := c.params[xm.StringCat("%arg", xm.I(argIdx))]
		if argSlot != nil {
			c.this = argSlot.ptr
			c.names["this"] = &slot{ptr: argSlot.ptr, t: fn.Receiver.Sem}
			c.params["this"] = c.names["this"]
		}
		argIdx++
	}
	// Bind parameters to local slots by name.
	for i, p := range fn.Params {
		as := c.params[xm.StringCat("%arg", xm.I(argIdx+i))]
		if as == nil {
			continue
		}
		s := &slot{ptr: as.ptr, t: p.Type}
		c.names[p.Name] = s
	}
	// Match checker ParamVars for AST params.
	if fn.Decl != nil {
		for i := range fn.Decl.Params {
			if i >= len(fn.Params) {
				break
			}
			if vi := g.info.ParamVars[&fn.Decl.Params[i]]; vi != nil {
				as := c.params[xm.StringCat("%arg", xm.I(argIdx+i))]
				if as != nil {
					c.locals[vi] = &slot{ptr: as.ptr, t: vi.Type}
				}
			}
		}
	}
	// Assign fields for implicit default constructors.
	if fn.IsCtor && fn.Receiver != nil {
		g.emitCtorPrologue(fn, c)
	}
	if fn.Decl != nil && fn.Decl.Body != nil {
		g.emitNonTargetBlock(fn.Decl.Body)
	}
	if !c.terminated {
		c.emit(g.defaultRet())
		c.terminated = true
	}
	g.curFn = saved
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) emitCtorPrologue(fn *checker.FuncInfo, c *fnCtx) {
	td := fn.Receiver
	// Load the incoming `this` pointer.
	if c.this == "" {
		c.this = c.temp()
		c.emit(xm.StringCat("  ", c.this, " = alloca ptr"))
		id := c.temp()
		c.emit(xm.StringCat("  ", id, " = call ptr @xm_alloc(i64 ", xm.I(slotBytes(td)), ", ptr @", g.typeInfoSym(td), ")"))
		c.emit(xm.StringCat("  store ptr ", id, ", ptr ", c.this))
	}
	obj := c.temp()
	c.emit(xm.StringCat("  ", obj, " = load ptr, ptr ", c.this))
	// Field initializers from the class declaration.
	g.emitFieldDefaults(td, obj)
	// Explicit constructor initializer list.
	for _, ci := range g.info.CtorInits[fn.Decl] {
		if ci.Base != nil {
			// Base fields are flattened into the derived layout; initialize them
			// against the same `this` pointer.
			g.emitCtorInitForBase(fn.Decl, ci, obj)
			continue
		}
		if ci.Field == nil || len(ci.Args) == 0 {
			continue
		}
		val, vt := g.expr(ci.Args[0])
		val = g.convert(val, vt, ci.Field.Type, ci.Args[0])
		off := g.fieldOffset(td, ci.Field)
		fp := c.temp()
		c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
		if isRefType(ci.Field.Type) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
		}
		c.emit(xm.StringCat("  store ", g.llFieldType(ci.Field.Type), " ", val, ", ptr ", fp))
		if isRefType(ci.Field.Type) {
			c.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
		}
	}
}

// emitFieldDefaults runs default field initializers (`i32 x = 3;`) for an
// allocated object. Explicit constructor initializer-list entries or positional
// literal arguments run afterwards and override these defaults.
func (g *gen) emitFieldDefaults(td *checker.TypeDef, obj string) {
	c := g.curFn
	for _, f := range td.AllFields {
		if f.Decl == nil || f.Decl.Init == nil {
			continue
		}
		val, vt := g.expr(f.Decl.Init)
		val = g.convert(val, vt, f.Type, f.Decl.Init)
		off := g.fieldOffset(td, f)
		fp := c.temp()
		c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(off)))
		if isRefType(f.Type) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
		}
		c.emit(xm.StringCat("  store ", g.llFieldType(f.Type), " ", val, ", ptr ", fp))
		if isRefType(f.Type) {
			c.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
		}
	}
}

func (g *gen) emitCtorInitForBase(decl *ast.FuncDecl, ci checker.CtorInit, baseThis string) {
	base := ci.Base
	if base == nil || base.Receiver == nil {
		return
	}
	if base.Decl != nil && len(base.Decl.InitList) > 0 {
		for _, bit := range base.Decl.InitList {
			if bit.Name == base.Receiver.Name {
				// Nested base init not supported beyond one level.
				continue
			}
			var fi *checker.FieldInfo
			for _, f := range base.Receiver.AllFields {
				if f.Name == bit.Name {
					fi = f
					break
				}
			}
			if fi == nil || len(bit.Args) == 0 {
				continue
			}
			val, vt := g.expr(bit.Args[0])
			val = g.convert(val, vt, fi.Type, bit.Args[0])
			off := g.fieldOffset(base.Receiver, fi)
			fp := g.curFn.temp()
			g.curFn.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", baseThis, ", i64 ", xm.I(off)))
			g.curFn.emit(xm.StringCat("  store ", g.llFieldType(fi.Type), " ", val, ", ptr ", fp))
		}
	}
	// Also if base ctor is a real function body (not the current ctor), call its prologue fields
	// via its InitList values already handled. For base ctor using assignment in body,
	// emit a call passing `baseThis` as receiver by treating it specially:
	_ = decl
	_ = baseThis
}

// ---------------------------------------------------------------------------
// Field layout
// ---------------------------------------------------------------------------

func slotBytes(td *checker.TypeDef) int64 {
	if td == nil {
		return 16
	}
	var off int64 = 16
	for _, f := range td.AllFields {
		align, size := fieldLayout(f.Type)
		if align > 0 {
			off = (off + align - 1) / align * align
		}
		off += size
	}
	if off < 16 {
		off = 16
	}
	return off
}

func fieldLayout(t *types.Type) (align, size int64) {
	if t == nil {
		return 8, 8
	}
	switch t.Kind {
	case types.KindBool, types.KindByte:
		return 1, 1
	case types.KindF64:
		return 8, 8
	case types.KindInt, types.KindUint, types.KindChar, types.KindEnum:
		b := t.IntBits()
		switch b {
		case 8:
			return 1, 1
		case 16:
			return 2, 2
		case 32:
			return 4, 4
		case 64:
			return 8, 8
		case 128:
			return 16, 16
		}
		return 4, 4
	}
	return 8, 8
}

func (g *gen) fieldOffset(td *checker.TypeDef, f *checker.FieldInfo) int64 {
	if td == nil || f == nil {
		return 16
	}
	var off int64 = 16
	for _, fl := range td.AllFields {
		align, size := fieldLayout(fl.Type)
		if align > 0 {
			off = (off + align - 1) / align * align
		}
		if fl == f || fl.Name == f.Name {
			return off
		}
		off += size
	}
	return off
}

func (g *gen) fieldOffsetByName(td *checker.TypeDef, name string) int64 {
	if td == nil {
		return 16
	}
	for _, f := range td.AllFields {
		if f.Name == name {
			return g.fieldOffset(td, f)
		}
	}
	return 16
}

// ---------------------------------------------------------------------------
// Statements
// ---------------------------------------------------------------------------

func (g *gen) emitBlock(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	g.emitBlockScoped(b, true)
}

// emitBlockScoped emits a block. explicit is true for a `{ ... }` written in
// the source, which is a valid target for block-level break/out; it is false
// for the implicit body of a function (whose exit is return, not break/out).
func (g *gen) emitBlockScoped(b *ast.BlockStmt, explicit bool) {
	if b == nil {
		return
	}
	c := g.curFn
	end := c.label("block_end")
	if b.Label != "" {
		end = c.label("label_end")
	}
	c.ctrl = append(c.ctrl, ctrlScope{kind: "block", label: b.Label, breakL: end, outL: end})
	for _, s := range b.Stmts {
		if c.terminated {
			break
		}
		g.stmt(s)
	}
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", end))
	}
	c.emit(xm.StringCat(end, ":"))
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.terminated = false
	_ = explicit
}

// emitNonTargetBlock emits a `{ ... }` that is not a target for block-level
// break/out (if/else branches, try/catch/finally, function and lambda bodies).
func (g *gen) emitNonTargetBlock(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	c := g.curFn
	end := c.label("block_end")
	for _, s := range b.Stmts {
		if c.terminated {
			break
		}
		g.stmt(s)
	}
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", end))
	}
	c.emit(xm.StringCat(end, ":"))
	c.terminated = false
}

// emitBranchBody emits a branch body. The `{ ... }` braces of an if/else
// branch are control-structure syntax, not an ordinary block: block-level
// break/out inside them target the enclosing explicit block, loop or switch.
func (g *gen) emitBranchBody(body ast.Stmt) {
	if b, ok := body.(*ast.BlockStmt); ok {
		g.emitNonTargetBlock(b)
		return
	}
	g.stmt(body)
}

// emitLoopBody emits the body of a loop. Its implicit `{ ... }` is a target
// for `out` (ending the current iteration) but never for `break`, which must
// reach the enclosing loop.
func (g *gen) emitLoopBody(body ast.Stmt) {
	if b, ok := body.(*ast.BlockStmt); ok {
		c := g.curFn
		end := c.label("body_end")
		c.ctrl = append(c.ctrl, ctrlScope{kind: "loop_body", outL: end})
		for _, s := range b.Stmts {
			if c.terminated {
				break
			}
			g.stmt(s)
		}
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", end))
		}
		c.emit(xm.StringCat(end, ":"))
		c.ctrl = c.ctrl[:len(c.ctrl)-1]
		c.terminated = false
		return
	}
	g.stmt(body)
}

func (g *gen) stmt(s ast.Stmt) {
	if s == nil {
		return
	}
	c := g.curFn
	switch st := s.(type) {
	case *ast.EmptyStmt:
	case *ast.BlockStmt:
		g.emitBlock(st)
	case *ast.ExprStmt:
		val, vt := g.expr(st.X)
		g.dropTmp(val, vt)
	case *ast.DeclStmt:
		g.declStmt(st.Decl)
	case *ast.LabeledStmt:
		g.stmt(st.Stmt)
	case *ast.IfStmt:
		g.ifStmt(st)
	case *ast.WhileStmt:
		g.whileStmt(st)
	case *ast.DoWhileStmt:
		g.doWhileStmt(st)
	case *ast.ForStmt:
		g.forStmt(st)
	case *ast.RangeForStmt:
		g.rangeForStmt(st)
	case *ast.SwitchStmt:
		g.switchStmt(st)
	case *ast.BreakStmt:
		g.emitBreak(st.Label)
	case *ast.ContinueStmt:
		if len(c.continueTo) > 0 {
			c.emit(xm.StringCat("  br label %", c.continueTo[len(c.continueTo)-1]))
			c.terminated = true
		}
	case *ast.OutStmt:
		g.emitOut(st.Label)
	case *ast.ReturnStmt:
		g.retStmt(st)
	case *ast.DeferStmt:
		// Deferred calls are lowered as immediate calls in this version.
		val, vt := g.expr(st.X)
		g.dropTmp(val, vt)
	case *ast.ThrowStmt:
		var exc string
		if st.X == nil {
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_exc_current()"))
			exc = r
		} else {
			exc, _ = g.expr(st.X)
			r := c.temp()
			c.emit(xm.StringCat("  ", r, " = call ptr @xm_exc_current()"))
			_ = r
		}
		c.emit(xm.StringCat("  call void @xm_throw(ptr ", exc, ")"))
		c.emit("  unreachable")
		c.terminated = true
	case *ast.TryStmt:
		g.tryStmt(st)
	case *ast.DestructureStmt:
		g.destructureStmt(st)
	case *ast.YieldStmt:
	}
}

func (g *gen) dropTmp(val string, vt *types.Type) {
	if !isRefType(vt) || val == "" || val == "null" {
		return
	}
	g.dropRef(val)
}

func (g *gen) emitBreak(label string) {
	c := g.curFn
	for i := len(c.ctrl) - 1; i >= 0; i-- {
		sc := c.ctrl[i]
		if label != "" {
			if sc.label == label {
				c.emit(xm.StringCat("  br label %", sc.breakL))
				c.terminated = true
				return
			}
			continue
		}
		switch sc.kind {
		case "block", "loop", "switch":
			c.emit(xm.StringCat("  br label %", sc.breakL))
			c.terminated = true
			return
		case "loop_body":
			continue
		}
	}
}

func (g *gen) emitOut(label string) {
	c := g.curFn
	for i := len(c.ctrl) - 1; i >= 0; i-- {
		sc := c.ctrl[i]
		if label != "" {
			if sc.label == label {
				c.emit(xm.StringCat("  br label %", sc.outL))
				c.terminated = true
				return
			}
			continue
		}
		c.emit(xm.StringCat("  br label %", sc.outL))
		c.terminated = true
		return
	}
}

func (g *gen) declStmt(d ast.Decl) {
	c := g.curFn
	switch x := d.(type) {
	case *ast.VarDecl:
		g.declLocalVar(x)
	case *ast.FuncDecl:
		// Local functions are lifted globally; nothing to do.
	case *ast.TypeAliasDecl:
	case *ast.ClassDecl:
	case *ast.EnumDecl:
	}
	_ = c
}

func (g *gen) declLocalVar(d *ast.VarDecl) {
	g.declLocalVarOpt(d, false)
}

// declLocalVarOpt declares a local variable. When deferOpt is true the
// initializer is a raw optional<T> held for later unwrapping into the slot
// (used by `if (auto x = opt)`); no conversion is applied yet.
func (g *gen) declLocalVarOpt(d *ast.VarDecl, deferOpt bool) {
	if d == nil {
		return
	}
	c := g.curFn
	vi := g.info.Vars[d]
	var t *types.Type
	if vi != nil && vi.Type != nil {
		t = vi.Type
	} else if ti := g.info.Types[d.Init]; ti != nil {
		t = ti
	} else {
		t = types.Unknown
	}
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	if deferOpt {
		// Temporarily holds the raw optional pointer until the then-branch
		// unwraps it into the value type.
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	s := &slot{name: d.Name, ptr: ptr, t: t}
	c.names[d.Name] = s
	if vi != nil {
		c.locals[vi] = s
	}
	// Track by name too, in case checker's VarInfo identity differs for redeclared loop vars.
	if d.Init != nil {
		val, vt := g.expr(d.Init)
		if deferOpt {
			c.emit(xm.StringCat("  store ptr ", val, ", ptr ", ptr))
			return
		}
		val = g.convert(val, vt, t, d.Init)
		if isRefType(t) {
			c.emit(xm.StringCat("  call void @xm_retain(ptr ", val, ")"))
		}
		c.emit(xm.StringCat("  store ", lt, " ", val, ", ptr ", ptr))
	} else if def, ok := g.defaultContainer(t); ok {
		c.emit(xm.StringCat("  store ", lt, " ", def, ", ptr ", ptr))
	} else {
		c.emit(xm.StringCat("  store ", lt, " ", zeroLL(lt), ", ptr ", ptr))
	}
}

// defaultContainer constructs an empty container for a default-initialized
// local variable (`vector<T> v;`, `map<K,V> m;`, `set<T> s;`), matching the
// language spec: declared-but-uninitialized containers are empty, not null.
func (g *gen) defaultContainer(t *types.Type) (string, bool) {
	if t == nil {
		return "", false
	}
	c := g.curFn
	switch t.Kind {
	case types.KindVector:
		elem := t.Elem
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = call ptr @xm_vec_new(i64 ", xm.I(elemSizeOf(elem)), ", i64 ", xm.I(boolInt(isRefType(elem))), ")"))
		return v, true
	case types.KindMap:
		keyT := t.Key
		valT := t.Elem
		m := c.temp()
		c.emit(xm.StringCat("  ", m, " = call ptr @xm_map_new(i64 ", xm.I(keySlotSize(keyT)), ", i64 ", xm.I(elemSizeOf(valT)), ", i64 ", xm.I(g.keyKind(keyT)), ", i64 ", xm.I(boolInt(isRefType(keyT))), ", i64 ", xm.I(boolInt(isRefType(valT))), ")"))
		return m, true
	case types.KindSet:
		elem := t.Elem
		s := c.temp()
		c.emit(xm.StringCat("  ", s, " = call ptr @xm_set_new(i64 ", xm.I(keySlotSize(elem)), ", i64 ", xm.I(boolInt(isRefType(elem))), ", i64 ", xm.I(g.keyKind(elem)), ")"))
		return s, true
	case types.KindArray:
		n := int64(t.ArrayLen)
		elem := t.Elem
		if elem == nil {
			elem = types.Unknown
		}
		a := c.temp()
		c.emit(xm.StringCat("  ", a, " = call ptr @xm_array_new(i64 ", xm.I(n), ", i64 ", xm.I(elemSizeOf(elem)), ", i64 ", xm.I(boolInt(isRefType(elem))), ")"))
		return a, true
	}
	return "", false
}

func (g *gen) lookupSlot(name string) *slot {
	c := g.curFn
	if s := c.names[name]; s != nil {
		return s
	}
	return nil
}

func (g *gen) lookupVar(vi *checker.VarInfo) *slot {
	if vi == nil {
		return nil
	}
	c := g.curFn
	// Only a slot bound to this exact VarInfo counts; name fallbacks can match
	// a same-named local from an outer block or a global variable and ignore
	// lexical scoping.
	if s := c.locals[vi]; s != nil {
		return s
	}
	if vi.IsThis {
		if c.this != "" {
			return &slot{ptr: c.this, t: vi.Type}
		}
		return nil
	}
	// Synthetic/captured params bound only by name when VarInfo identity isn't
	// available in checker maps (e.g. receiver `this` or unmatched decls).
	if vi.Global || vi.Static || vi.Decl != nil {
		return nil
	}
	if s := c.names[vi.Name]; s != nil {
		return s
	}
	return nil
}

// ---------------------------------------------------------------------------
// Condition lowering
// ---------------------------------------------------------------------------

// cond evaluates an expression as a boolean i1 value.
func (g *gen) cond(e ast.Expr) string {
	c := g.curFn
	val, vt := g.expr(e)
	if vt != nil && (vt.Kind == types.KindBool) {
		// already i1
		if vt.Kind == types.KindBool {
			if isRefType(vt) {
				r := c.temp()
				c.emit(xm.StringCat("  ", r, " = icmp ne ptr ", val, ", null"))
				g.dropRef(val)
				return r
			}
			return val
		}
	}
	if isRefType(vt) || vt.Kind == types.KindNil {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = icmp ne ptr ", val, ", null"))
		g.dropRef(val)
		return r
	}
	if vt.Kind == types.KindOptional {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_opt_has(ptr ", val, ")"))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b
	}
	if vt.Kind == types.KindUnknown {
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_box_to_bool(ptr ", val, ")"))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		return b
	}
	// Numeric / anything else: non-zero
	lt := g.llType(vt)
	if lt == "double" {
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = fcmp une double ", val, ", 0.0"))
		return b
	}
	z := zeroLL(lt)
	b := c.temp()
	c.emit(xm.StringCat("  ", b, " = icmp ne ", lt, " ", val, ", ", z))
	return b
}

func (g *gen) dropRef(val string) {
	if val == "" || val == "null" || strings.HasPrefix(val, "@") {
		// Immortal literals/globals are never released from generated code.
		return
	}
	if g.curFn.dropped == nil {
		g.curFn.dropped = map[string]bool{}
	}
	if g.curFn.dropped[val] {
		return
	}
	g.curFn.dropped[val] = true
	g.curFn.emit(xm.StringCat("  call void @xm_release(ptr ", val, ")"))
}

// ---------------------------------------------------------------------------
// Control flow
// ---------------------------------------------------------------------------

func (g *gen) ifStmt(s *ast.IfStmt) {
	c := g.curFn
	var optRaw string
	if s.Init != nil {
		vi := g.info.Vars[s.Init]
		wrap := vi != nil && vi.ImplicitThis
		g.declLocalVarOpt(s.Init, wrap)
		if wrap {
			// Optional unwrap: `if (auto x = opt)`. The condition variable slot
			// holds the unwrapped value, so keep the raw optional separately.
			optRaw = c.temp()
			c.emit(xm.StringCat("  ", optRaw, " = alloca ptr"))
			rawv := c.temp()
			c.emit(xm.StringCat("  ", rawv, " = load ptr, ptr ", g.lookupSlot(s.Init.Name).ptr))
			c.emit(xm.StringCat("  store ptr ", rawv, ", ptr ", optRaw))
		}
	}
	var condv string
	if s.Init != nil && s.Init.Init == s.Cond && s.Cond != nil {
		sl := g.lookupSlot(s.Init.Name)
		if optRaw != "" {
			rawv := c.temp()
			c.emit(xm.StringCat("  ", rawv, " = load ptr, ptr ", optRaw))
			has := c.temp()
			c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", rawv, ")"))
			condv = c.temp()
			c.emit(xm.StringCat("  ", condv, " = icmp ne i64 ", has, ", 0"))
		} else {
			condv = g.loadSlotCond(sl)
		}
	} else {
		condv = g.cond(s.Cond)
	}
	thenL := c.label("then")
	elseL := c.label("else")
	endL := c.label("endif")
	if s.HasElse && s.Else != nil {
		c.emit(xm.StringCat("  br i1 ", condv, ", label %", thenL, ", label %", elseL))
	} else {
		c.emit(xm.StringCat("  br i1 ", condv, ", label %", thenL, ", label %", endL))
	}
	c.emit(xm.StringCat(thenL, ":"))
	c.terminated = false
	if optRaw != "" {
		if vi := g.info.Vars[s.Init]; vi != nil {
			// Unwrap the optional held in optRaw into the condition variable slot.
			sl := g.lookupSlot(s.Init.Name)
			lt := g.llType(vi.Type)
			raw := c.temp()
			c.emit(xm.StringCat("  ", raw, " = load ptr, ptr ", optRaw))
			data := c.temp()
			c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", raw, ")"))
			if isRefType(vi.Type) {
				u := c.temp()
				c.emit(xm.StringCat("  ", u, " = load ptr, ptr ", data))
				c.emit(xm.StringCat("  call void @xm_retain(ptr ", u, ")"))
				c.emit(xm.StringCat("  store ptr ", u, ", ptr ", sl.ptr))
			} else {
				u := c.temp()
				c.emit(xm.StringCat("  ", u, " = load ", lt, ", ptr ", data))
				c.emit(xm.StringCat("  store ", lt, " ", u, ", ptr ", sl.ptr))
			}
		}
	}
	g.emitBranchBody(s.Then)
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", endL))
	}
	if s.HasElse && s.Else != nil {
		c.emit(xm.StringCat(elseL, ":"))
		c.terminated = false
		g.emitBranchBody(s.Else)
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", endL))
		}
	}
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) loadSlotCond(sl *slot) string {
	c := g.curFn
	if sl == nil {
		return "false"
	}
	if isRefType(sl.t) {
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", sl.ptr))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne ptr ", v, ", null"))
		return b
	}
	lt := g.llType(sl.t)
	v := c.temp()
	c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", sl.ptr))
	b := c.temp()
	if lt == "double" {
		c.emit(xm.StringCat("  ", b, " = fcmp une double ", v, ", 0.0"))
	} else {
		c.emit(xm.StringCat("  ", b, " = icmp ne ", lt, " ", v, ", ", zeroLL(lt)))
	}
	return b
}

func (g *gen) whileStmt(s *ast.WhileStmt) {
	c := g.curFn
	condL := c.label("while_cond")
	bodyL := c.label("while_body")
	endL := c.label("while_end")
	c.emit(xm.StringCat("  br label %", condL))
	c.emit(xm.StringCat(condL, ":"))
	c.terminated = false
	condv := g.cond(s.Cond)
	c.emit(xm.StringCat("  br i1 ", condv, ", label %", bodyL, ", label %", endL))
	c.ctrl = append(c.ctrl, ctrlScope{kind: "loop", breakL: endL})
	c.continueTo = append(c.continueTo, condL)
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	g.emitLoopBody(s.Body)
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", condL))
	}
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.continueTo = c.continueTo[:len(c.continueTo)-1]
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) doWhileStmt(s *ast.DoWhileStmt) {
	c := g.curFn
	bodyL := c.label("do_body")
	condL := c.label("do_cond")
	endL := c.label("do_end")
	c.emit(xm.StringCat("  br label %", bodyL))
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	c.ctrl = append(c.ctrl, ctrlScope{kind: "loop", breakL: endL})
	c.continueTo = append(c.continueTo, condL)
	g.emitLoopBody(s.Body)
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", condL))
	}
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.continueTo = c.continueTo[:len(c.continueTo)-1]
	c.emit(xm.StringCat(condL, ":"))
	c.terminated = false
	condv := g.cond(s.Cond)
	c.emit(xm.StringCat("  br i1 ", condv, ", label %", bodyL, ", label %", endL))
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) forStmt(s *ast.ForStmt) {
	c := g.curFn
	if s.Init != nil {
		g.stmt(s.Init)
	}
	condL := c.label("for_cond")
	bodyL := c.label("for_body")
	stepL := c.label("for_step")
	endL := c.label("for_end")
	c.emit(xm.StringCat("  br label %", condL))
	c.emit(xm.StringCat(condL, ":"))
	c.terminated = false
	if s.Cond != nil {
		condv := g.cond(s.Cond)
		c.emit(xm.StringCat("  br i1 ", condv, ", label %", bodyL, ", label %", endL))
	} else {
		c.emit(xm.StringCat("  br label %", bodyL))
	}
	c.ctrl = append(c.ctrl, ctrlScope{kind: "loop", breakL: endL})
	c.continueTo = append(c.continueTo, stepL)
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	g.emitLoopBody(s.Body)
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", stepL))
	}
	c.emit(xm.StringCat(stepL, ":"))
	c.terminated = false
	if s.Step != nil {
		val, vt := g.expr(s.Step)
		g.dropTmp(val, vt)
	}
	c.emit(xm.StringCat("  br label %", condL))
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.continueTo = c.continueTo[:len(c.continueTo)-1]
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) rangeForStmt(s *ast.RangeForStmt) {
	c := g.curFn
	ri := g.info.RangeVars[s]
	iterT := g.typeOf(s.Iterable)
	pushRef := func(v string) {
		if iterT != nil && isRefType(iterT) {
			g.curFn.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
		}
	}
	_ = pushRef
	var iter, endVal string
	var idxSlot *slot
	var keySlot, valSlot *slot
	var declSlot *slot
	body := func() {}

	switch ri.Kind {
	case "vector", "array", "set", "unknown":
		iter, _ = g.expr(s.Iterable)
		// Materialize into a local slot so loop body preserves it.
		islot := c.temp()
		c.emit(xm.StringCat("  ", islot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", iter, ", ptr ", islot))
		_ = islot
		var idxAlloca string
		if ri.Kind == "set" {
			idxAlloca = g.allocI64(c, 0)
			endVal = c.temp()
			c.emit(xm.StringCat("  ", endVal, " = call i64 @xm_set_size(ptr ", iter, ")"))
		} else {
			idxAlloca = g.allocI64(c, 0)
			endVal = g.seqLen(c, ri.Kind, iter)
		}
		idxSlot = &slot{ptr: idxAlloca, t: types.I64}
		if ri.DeclVar != nil {
			declSlot = g.declFromSlot(ri.DeclVar, true)
		}
		body = func() {
			if declSlot != nil {
				ri2 := g.info.RangeVars[s]
				idx := c.temp()
				c.emit(xm.StringCat("  ", idx, " = load i64, ptr ", idxSlot.ptr))
				g.assignRangeElem(ri2.Kind, iter, idx, declSlot, ri2.Elem)
			}
		}
	case "map":
		iter, _ = g.expr(s.Iterable)
		islot := c.temp()
		c.emit(xm.StringCat("  ", islot, " = alloca ptr"))
		c.emit(xm.StringCat("  store ptr ", iter, ", ptr ", islot))
		idxSlot = &slot{ptr: g.allocI64(c, 0), t: types.I64}
		endVal = c.temp()
		c.emit(xm.StringCat("  ", endVal, " = call i64 @xm_map_size(ptr ", iter, ")"))
		if len(ri.Names) >= 1 {
			keySlot = g.declFromSlot(ri.Names[0], true)
		}
		if len(ri.Names) >= 2 {
			valSlot = g.declFromSlot(ri.Names[1], true)
		}
		if ri.DeclVar != nil && len(ri.Names) == 0 {
			declSlot = g.declFromSlot(ri.DeclVar, true)
		}
		body = func() {
			idx := c.temp()
			c.emit(xm.StringCat("  ", idx, " = load i64, ptr ", idxSlot.ptr))
			if keySlot != nil {
				kp := c.temp()
				c.emit(xm.StringCat("  ", kp, " = call ptr @xm_map_key_at(ptr ", iter, ", i64 ", idx, ")"))
				g.storeFromRuntime(kp, keySlot, ri.KeyType)
			}
			if valSlot != nil {
				vp := c.temp()
				c.emit(xm.StringCat("  ", vp, " = call ptr @xm_map_val_at(ptr ", iter, ", i64 ", idx, ")"))
				g.storeFromRuntime(vp, valSlot, ri.ValType)
			} else if declSlot != nil {
				// `for (auto e : m)` binds an entry struct { key, value }.
				kp := c.temp()
				c.emit(xm.StringCat("  ", kp, " = call ptr @xm_map_key_at(ptr ", iter, ", i64 ", idx, ")"))
				vp := c.temp()
				c.emit(xm.StringCat("  ", vp, " = call ptr @xm_map_val_at(ptr ", iter, ", i64 ", idx, ")"))
				td := typeDefOfType(declSlot.t)
				if td != nil && len(td.AllFields) >= 2 {
					obj := c.temp()
					c.emit(xm.StringCat("  ", obj, " = call ptr @xm_alloc(i64 ", xm.I(slotBytes(td)), ", ptr null)"))
					kf := td.AllFields[0]
					kfp := c.temp()
					c.emit(xm.StringCat("  ", kfp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(g.fieldOffset(td, kf))))
					g.storeFromRuntimeAs(kp, kfp, kf.Type)
					vf := td.AllFields[1]
					vfp := c.temp()
					c.emit(xm.StringCat("  ", vfp, " = getelementptr inbounds i8, ptr ", obj, ", i64 ", xm.I(g.fieldOffset(td, vf))))
					g.storeFromRuntimeAs(vp, vfp, vf.Type)
					c.emit(xm.StringCat("  store ptr ", obj, ", ptr ", declSlot.ptr))
				} else {
					g.storeFromRuntime(kp, declSlot, ri.KeyType)
				}
			}
		}
	case "string":
		iter, _ = g.expr(s.Iterable)
		idxSlot = &slot{ptr: g.allocI64(c, 0), t: types.I64}
		endVal = c.temp()
		c.emit(xm.StringCat("  ", endVal, " = call i64 @xm_str_len(ptr ", iter, ")"))
		if ri.DeclVar != nil {
			declSlot = g.declFromSlot(ri.DeclVar, true)
		}
		body = func() {
			if declSlot != nil {
				idx := c.temp()
				c.emit(xm.StringCat("  ", idx, " = load i64, ptr ", idxSlot.ptr))
				ch := c.temp()
				c.emit(xm.StringCat("  ", ch, " = call i64 @xm_str_char_at(ptr ", iter, ", i64 ", idx, ")"))
				c.emit(xm.StringCat("  store ", c.g.llType(declSlot.t), " ", ch, ", ptr ", declSlot.ptr))
			}
		}
	case "range":
		// `for (auto i : 0..n)` or `for (i32 i : a..b)`
		re, ok := s.Iterable.(*ast.RangeExpr)
		if ok {
			iter = "null"
			startv, _ := g.expr(re.Start)
			idxSlot = &slot{ptr: g.allocI64(c, 0), t: types.I64}
			start := g.toI64(startv, g.typeOf(re.Start))
			c.emit(xm.StringCat("  store i64 ", start, ", ptr ", idxSlot.ptr))
			endv, _ := g.expr(re.End)
			endRaw := g.toI64(endv, g.typeOf(re.End))
			endVal = endRaw
			if re.Inclusive {
				endVal = c.temp()
				c.emit(xm.StringCat("  ", endVal, " = add i64 ", endRaw, ", 1"))
			}
			if ri.DeclVar != nil {
				declSlot = g.declFromSlot(ri.DeclVar, true)
			}
			body = func() {
				if declSlot != nil {
					idx := c.temp()
					c.emit(xm.StringCat("  ", idx, " = load i64, ptr ", idxSlot.ptr))
					cv := g.convertInt64To(idx, declSlot.t)
					c.emit(xm.StringCat("  store ", c.g.llType(declSlot.t), " ", cv, ", ptr ", declSlot.ptr))
				}
			}
		}
	case "enum":
		iter, _ = g.expr(s.Iterable)
		idxSlot = &slot{ptr: g.allocI64(c, 0), t: types.I64}
		if ri.Enum != nil {
			endVal = c.temp()
			c.emit(xm.StringCat("  ", endVal, " = call i64 @xm_enum_count(i64 ", xm.I(ri.Enum.TypeID), ")"))
		} else {
			endVal = "0"
		}
		if ri.DeclVar != nil {
			declSlot = g.declFromSlot(ri.DeclVar, true)
		}
	case "optional":
		iter, _ = g.expr(s.Iterable)
		has := c.temp()
		c.emit(xm.StringCat("  ", has, " = call i64 @xm_opt_has(ptr ", iter, ")"))
		condv := c.temp()
		c.emit(xm.StringCat("  ", condv, " = icmp ne i64 ", has, ", 0"))
		bodyL := c.label("range_body")
		endL := c.label("range_end")
		c.emit(xm.StringCat("  br i1 ", condv, ", label %", bodyL, ", label %", endL))
		c.emit(xm.StringCat(bodyL, ":"))
		c.terminated = false
		if ri.DeclVar != nil {
			declSlot = g.declFromSlot(ri.DeclVar, true)
			data := c.temp()
			c.emit(xm.StringCat("  ", data, " = call ptr @xm_opt_data(ptr ", iter, ")"))
			g.storeFromRuntime(data, declSlot, ri.Elem)
		}
		c.ctrl = append(c.ctrl, ctrlScope{kind: "loop", breakL: endL})
		c.continueTo = append(c.continueTo, bodyL)
		g.emitLoopBody(s.Body)
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", endL))
		}
		c.ctrl = c.ctrl[:len(c.ctrl)-1]
		c.continueTo = c.continueTo[:len(c.continueTo)-1]
		c.emit(xm.StringCat(endL, ":"))
		c.terminated = false
		return
	default:
		// Unknown range kind: evaluate iterable and skip loop.
		v, t := g.expr(s.Iterable)
		g.dropTmp(v, t)
		return
	}
	if idxSlot == nil || iter == "" {
		return
	}
	// Save iterable in a stable alloca to survive body evaluation (ref already held by expression temp).
	iterSlot := c.temp()
	c.emit(xm.StringCat("  ", iterSlot, " = alloca ptr"))
	c.emit(xm.StringCat("  store ptr ", iter, ", ptr ", iterSlot))
	condL := c.label("range_cond")
	bodyL := c.label("range_body")
	stepL := c.label("range_step")
	endL := c.label("range_end")
	c.emit(xm.StringCat("  br label %", condL))
	c.emit(xm.StringCat(condL, ":"))
	c.terminated = false
	cur := c.temp()
	c.emit(xm.StringCat("  ", cur, " = load i64, ptr ", idxSlot.ptr))
	cmp := c.temp()
	c.emit(xm.StringCat("  ", cmp, " = icmp slt i64 ", cur, ", ", endVal))
	c.emit(xm.StringCat("  br i1 ", cmp, ", label %", bodyL, ", label %", endL))
	c.emit(xm.StringCat(bodyL, ":"))
	c.terminated = false
	curIter := c.temp()
	c.emit(xm.StringCat("  ", curIter, " = load ptr, ptr ", iterSlot))
	iter = curIter
	// Declare slot
	if declSlot != nil && s.Decl != nil {
		// already created above via declFromSlot with no init; body function stores
		_ = declSlot
	}
	// Do body preparation
	// Temporarily swap a marker to allow body closure capture of iter.
	select {
	default:
	}
	// Call body closure (uses `iter` variable captured by reference)
	// body is defined in switch above but `iter` local was captured at definition time.
	// Rebind via a wrapper: store iter into a dedicated slot before calling body.
	if ri.Kind == "enum" && declSlot != nil {
		idx := c.temp()
		c.emit(xm.StringCat("  ", idx, " = load i64, ptr ", idxSlot.ptr))
		if ri.Enum != nil {
			vals := make([]string, 0, len(ri.Enum.Members))
			for _, mem := range ri.Enum.Members {
				vals = append(vals, xm.I(mem.Value))
			}
			// Simple linear mapping: member index -> value.
			// Implemented via chain of selects based on index.
			v := "0"
			for i := len(vals) - 1; i >= 0; i-- {
				sel := c.temp()
				cond := c.temp()
				c.emit(xm.StringCat("  ", cond, " = icmp eq i64 ", idx, ", ", xm.I(i)))
				c.emit(xm.StringCat("  ", sel, " = select i1 ", cond, ", i64 ", vals[i], ", i64 ", v))
				v = sel
			}
			c.emit(xm.StringCat("  store ", c.g.llType(declSlot.t), " ", g.convertInt64To(v, declSlot.t), ", ptr ", declSlot.ptr))
		}
	} else {
		body()
	}
	c.ctrl = append(c.ctrl, ctrlScope{kind: "loop", breakL: endL})
	c.continueTo = append(c.continueTo, stepL)
	g.emitLoopBody(s.Body)
	if !c.terminated {
		c.emit(xm.StringCat("  br label %", stepL))
	}
	c.emit(xm.StringCat(stepL, ":"))
	c.terminated = false
	next := c.temp()
	c.emit(xm.StringCat("  ", next, " = add i64 ", cur, ", 1"))
	c.emit(xm.StringCat("  store i64 ", next, ", ptr ", idxSlot.ptr))
	c.emit(xm.StringCat("  br label %", condL))
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.continueTo = c.continueTo[:len(c.continueTo)-1]
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
}

func (g *gen) allocI64(c *fnCtx, init int64) string {
	p := c.temp()
	c.emit(xm.StringCat("  ", p, " = alloca i64"))
	c.emit(xm.StringCat("  store i64 ", xm.I(init), ", ptr ", p))
	return p
}

func (g *gen) seqLen(c *fnCtx, kind, iter string) string {
	r := c.temp()
	switch kind {
	case "array":
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_array_len(ptr ", iter, ")"))
	default:
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_vec_size(ptr ", iter, ")"))
	}
	return r
}

func (g *gen) declFromSlot(vi *checker.VarInfo, nilInit bool) *slot {
	c := g.curFn
	if vi == nil {
		return nil
	}
	lt := g.llType(vi.Type)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	s := &slot{name: vi.Name, ptr: ptr, t: vi.Type}
	c.locals[vi] = s
	c.names[vi.Name] = s
	_ = nilInit
	return s
}

func (g *gen) storeFromRuntime(ptr string, sl *slot, t *types.Type) {
	c := g.curFn
	if sl == nil || ptr == "" {
		return
	}
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	v := c.temp()
	if isRefType(t) || t == nil || t.Kind == types.KindUnknown {
		c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", ptr))
		c.emit(xm.StringCat("  store ptr ", v, ", ptr ", sl.ptr))
		return
	}
	if lt == "i8" || lt == "i16" || lt == "i32" || lt == "i64" {
		// Runtime slots are always i64-aligned for numeric elements.
		rv := c.temp()
		c.emit(xm.StringCat("  ", rv, " = load i64, ptr ", ptr))
		cv := g.convertInt64To(rv, t)
		c.emit(xm.StringCat("  store ", lt, " ", cv, ", ptr ", sl.ptr))
		return
	}
	if lt == "double" {
		c.emit(xm.StringCat("  ", v, " = load double, ptr ", ptr))
		c.emit(xm.StringCat("  store double ", v, ", ptr ", sl.ptr))
		return
	}
	c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", ptr))
	c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", sl.ptr))
}

// storeFromRuntimeAs loads the value of type t from a runtime slot address and
// stores it directly at destAddr keeping LLVM types consistent with the field.
func (g *gen) storeFromRuntimeAs(ptr, destAddr string, t *types.Type) {
	c := g.curFn
	lt := g.llType(t)
	if lt == "void" {
		lt = "ptr"
	}
	if isRefType(t) {
		v := c.temp()
		c.emit(xm.StringCat("  ", v, " = load ptr, ptr ", ptr))
		c.emit(xm.StringCat("  call void @xm_retain(ptr ", v, ")"))
		c.emit(xm.StringCat("  store ptr ", v, ", ptr ", destAddr))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", v, ")"))
		return
	}
	if lt == "i8" || lt == "i16" || lt == "i32" || lt == "i64" {
		rv := c.temp()
		c.emit(xm.StringCat("  ", rv, " = load i64, ptr ", ptr))
		cv := g.convertInt64To(rv, t)
		c.emit(xm.StringCat("  store ", lt, " ", cv, ", ptr ", destAddr))
		return
	}
	v := c.temp()
	c.emit(xm.StringCat("  ", v, " = load ", lt, ", ptr ", ptr))
	c.emit(xm.StringCat("  store ", lt, " ", v, ", ptr ", destAddr))
}

func (g *gen) assignRangeElem(kind, iter, idx string, sl *slot, elemT *types.Type) {
	c := g.curFn
	lt := g.llType(elemT)
	if lt == "void" {
		lt = "ptr"
	}
	switch kind {
	case "array":
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", iter, ", i64 ", idx, ")"))
		g.storeFromRuntime(p, sl, elemT)
	case "vector":
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", iter, ", i64 ", idx, ")"))
		g.storeFromRuntime(p, sl, elemT)
	case "set":
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_set_at(ptr ", iter, ", i64 ", idx, ")"))
		g.storeFromRuntime(p, sl, elemT)
	case "unknown":
		p := c.temp()
		c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", iter, ", i64 ", idx, ")"))
		g.storeFromRuntime(p, sl, elemT)
	default:
		_ = lt
	}
}

func (g *gen) switchStmt(s *ast.SwitchStmt) {
	c := g.curFn
	if s.Init != nil {
		g.declLocalVar(s.Init)
	}
	var exprVal string
	exprT := g.typeOf(s.Expr)
	isStr := exprT != nil && exprT.Kind == types.KindString
	if s.Expr != nil {
		exprVal, _ = g.expr(s.Expr)
	}
	// Store condition value in an alloca (drops ref at end).
	condSlot := c.temp()
	lt := g.llType(exprT)
	if lt == "void" {
		lt = "ptr"
	}
	c.emit(xm.StringCat("  ", condSlot, " = alloca ", lt))
	if exprVal != "" {
		c.emit(xm.StringCat("  store ", lt, " ", exprVal, ", ptr ", condSlot))
	}
	endL := c.label("switch_end")
	caseLs := make([]string, len(s.Cases))
	for i := range s.Cases {
		caseLs[i] = c.label("case")
	}
	defaultL := endL
	for i := range s.Cases {
		if s.Cases[i].Default {
			defaultL = caseLs[i]
		}
	}
	// Dispatch comparisons sequentially. The first comparison falls through
	// from the value store; each subsequent comparison is entered via the
	// false edge of the previous one. The last comparison's false edge goes
	// directly to the default case (or the switch end label).
	nextL := c.label("switch_next")
	first := true
	for i := range s.Cases {
		cl := &s.Cases[i]
		if cl.Default {
			continue
		}
		if !first {
			c.emit(xm.StringCat(nextL, ":"))
		}
		first = false
		nl := defaultL
		for j := i + 1; j < len(s.Cases); j++ {
			if !s.Cases[j].Default {
				nl = c.label("switch_next")
				break
			}
		}
		matched := "false"
		for _, ce := range cl.Exprs {
			var cmpi string
			if isStr {
				sv, st := g.expr(ce)
				cur := c.temp()
				c.emit(xm.StringCat("  ", cur, " = load ptr, ptr ", condSlot))
				eq := c.temp()
				c.emit(xm.StringCat("  ", eq, " = call i64 @xm_str_eq(ptr ", cur, ", ptr ", sv, ")"))
				g.dropRef(sv)
				cmpi = c.temp()
				c.emit(xm.StringCat("  ", cmpi, " = icmp ne i64 ", eq, ", 0"))
				_ = st
			} else {
				val, vt := g.expr(ce)
				cur := c.temp()
				c.emit(xm.StringCat("  ", cur, " = load ", lt, ", ptr ", condSlot))
				cv := g.convert(val, vt, exprT, ce)
				cmpi = c.temp()
				if lt == "double" {
					c.emit(xm.StringCat("  ", cmpi, " = fcmp oeq double ", cur, ", ", cv))
				} else {
					c.emit(xm.StringCat("  ", cmpi, " = icmp eq ", lt, " ", cur, ", ", cv))
				}
			}
			if matched == "false" {
				matched = cmpi
			} else {
				or := c.temp()
				c.emit(xm.StringCat("  ", or, " = or i1 ", matched, ", ", cmpi))
				matched = or
			}
		}
		c.emit(xm.StringCat("  br i1 ", matched, ", label %", caseLs[i], ", label %", nl))
		nextL = nl
	}
	c.emit(xm.StringCat("  br label %", defaultL))
	c.ctrl = append(c.ctrl, ctrlScope{kind: "switch", breakL: endL, outL: endL})
	for i := range s.Cases {
		cl := &s.Cases[i]
		c.emit(xm.StringCat(caseLs[i], ":"))
		c.terminated = false
		for _, bs := range cl.Body {
			if c.terminated {
				break
			}
			g.stmt(bs)
		}
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", endL))
		}
	}
	c.ctrl = c.ctrl[:len(c.ctrl)-1]
	c.emit(xm.StringCat(endL, ":"))
	c.terminated = false
	if exprVal != "" && isRefType(exprT) {
		cur := c.temp()
		c.emit(xm.StringCat("  ", cur, " = load ptr, ptr ", condSlot))
		c.emit(xm.StringCat("  call void @xm_release(ptr ", cur, ")"))
	}
}

func (g *gen) retStmt(s *ast.ReturnStmt) {
	c := g.curFn
	if len(s.Multi) > 0 {
		// Build a tuple in a vector/box form: represent as xm_vec of boxed values.
		vec := c.temp()
		c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 1)"))
		for _, e := range s.Multi {
			box := g.boxExpr(e)
			slot := c.temp()
			c.emit(xm.StringCat("  ", slot, " = alloca ptr"))
			c.emit(xm.StringCat("  store ptr ", box, ", ptr ", slot))
			c.emit(xm.StringCat("  call void @xm_vec_push(ptr ", vec, ", ptr ", slot, ")"))
			g.dropRef(box)
		}
		c.emit(xm.StringCat("  ret ptr ", vec))
		c.terminated = true
		return
	}
	if s.Value == nil {
		c.emit("  ret void")
		c.terminated = true
		return
	}
	val, vt := g.expr(s.Value)
	if c.retT != nil && c.retT.Kind != types.KindVoid {
		val = g.convert(val, vt, c.retT, s.Value)
	}
	if c.retLL == "void" {
		g.dropTmp(val, vt)
		c.emit("  ret void")
	} else {
		c.emit(xm.StringCat("  ret ", c.retLL, " ", val))
	}
	c.terminated = true
}

func (g *gen) tryStmt(s *ast.TryStmt) {
	c := g.curFn
	// jmp_buf buffer on the stack (192 bytes on Darwin arm64).
	buf := c.temp()
	c.emit(xm.StringCat("  ", buf, " = alloca [48 x i32], align 16"))
	c.emit(xm.StringCat("  call void @xm_try_enter(ptr ", buf, ")"))
	rv := c.temp()
	c.emit(xm.StringCat("  ", rv, " = call i64 @setjmp(ptr ", buf, ")"))
	matched := c.temp()
	c.emit(xm.StringCat("  ", matched, " = icmp ne i64 ", rv, ", 0"))
	catchL := c.label("catch")
	afterL := c.label("try_after")
	c.emit(xm.StringCat("  br i1 ", matched, ", label %", catchL, ", label %", afterL))
	c.emit(xm.StringCat(afterL, ":"))
	c.terminated = false
	g.emitNonTargetBlock(s.Body)
	if !c.terminated {
		c.emit("  call void @xm_try_leave()")
		c.emit(xm.StringCat("  br label %", afterL, "_done"))
	}
	c.emit(xm.StringCat(catchL, ":"))
	c.terminated = false
	// Pop the try frame on the catch path (xm_throw doesn't pop).
	c.emit("  call void @xm_try_leave()")
	exc := c.temp()
	c.emit(xm.StringCat("  ", exc, " = call ptr @xm_exc_current()"))
	// Preserve last-resort rethrow path.
	hasCatchAll := false
	for i := range s.Catches {
		if s.Catches[i].All {
			hasCatchAll = true
		}
	}
	nextLbl := c.label("catch_next")
	for i := range s.Catches {
		cc := &s.Catches[i]
		if cc.All {
			if cc.Name != "" {
				sl := g.declCatchVar(cc)
				if sl != nil {
					lt := g.llType(sl.t)
					if isRefType(sl.t) {
						c.emit(xm.StringCat("  store ptr ", exc, ", ptr ", sl.ptr))
					} else {
						cv := g.convertInt64To(exc, sl.t)
						c.emit(xm.StringCat("  store ", lt, " ", cv, ", ptr ", sl.ptr))
					}
				}
			}
			g.emitNonTargetBlock(cc.Body)
			break
		}
		ct := g.info.CatchTypes[cc]
		if ct == nil {
			ct = types.Unknown
		}
		tid := runtimeTypeID(ct)
		is := c.temp()
		c.emit(xm.StringCat("  ", is, " = call i64 @xm_type_is(ptr ", exc, ", i64 ", xm.I(tid), ")"))
		ok := c.temp()
		c.emit(xm.StringCat("  ", ok, " = icmp ne i64 ", is, ", 0"))
		bodyL := c.label("catch_body")
		next := c.label("catch_try")
		c.emit(xm.StringCat("  br i1 ", ok, ", label %", bodyL, ", label %", next))
		c.emit(xm.StringCat(bodyL, ":"))
		c.terminated = false
		if cc.Name != "" {
			sl := g.declCatchVar(cc)
			if sl != nil {
				lt := g.llType(sl.t)
				if isRefType(sl.t) {
					c.emit(xm.StringCat("  store ptr ", exc, ", ptr ", sl.ptr))
				} else {
					cv := g.convertInt64To(exc, sl.t)
					c.emit(xm.StringCat("  store ", lt, " ", cv, ", ptr ", sl.ptr))
				}
			}
		}
		g.emitNonTargetBlock(cc.Body)
		if !c.terminated {
			c.emit(xm.StringCat("  br label %", afterL, "_done"))
		}
		c.emit(xm.StringCat(next, ":"))
		c.terminated = false
	}
	_ = nextLbl
	if !c.terminated {
		if hasCatchAll {
			c.emit(xm.StringCat("  br label %", afterL, "_done"))
		} else {
			// Rethrow uncaught exception.
			c.emit(xm.StringCat("  call void @xm_throw(ptr ", exc, ")"))
			c.emit("  unreachable")
		}
	}
	c.emit(xm.StringCat(afterL, "_done:"))
	c.terminated = false
	if s.Finally != nil {
		g.emitNonTargetBlock(s.Finally)
	}
}

func (g *gen) declCatchVar(cc *ast.CatchClause) *slot {
	c := g.curFn
	ct := g.info.CatchTypes[cc]
	if ct == nil {
		ct = types.Unknown
	}
	// Find the VarInfo created by the checker via name lookup in local scopes is not exposed;
	// create a slot keyed by name.
	lt := g.llType(ct)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	s := &slot{name: cc.Name, ptr: ptr, t: ct}
	c.names[cc.Name] = s
	return s
}

func (g *gen) destructureStmt(s *ast.DestructureStmt) {
	c := g.curFn
	vars := g.info.Destructs[s]
	val, vt := g.expr(s.Value)
	if s.Object {
		for i, vi := range vars {
			fieldName := s.Names[i]
			if i < len(s.Fields) {
				fieldName = s.Fields[i]
			}
			if vt != nil && vt.Kind == types.KindMap {
				key := g.stringGlobal(fieldName)
				slotPtr := c.temp()
				if isRefType(vi.Type) || vi.Type.Kind == types.KindUnknown {
					c.emit(xm.StringCat("  ", slotPtr, " = call ptr @xm_map_get_ptr(ptr ", val, ", ptr ", key, ")"))
				} else {
					c.emit(xm.StringCat("  ", slotPtr, " = call ptr @xm_map_get_ptr(ptr ", val, ", ptr ", key, ")"))
				}
				sl := g.ensureDestSlot(vi)
				g.storeFromRuntime(slotPtr, sl, vi.Type)
			} else if td := typeDefOfType(vt); td != nil {
				off := g.fieldOffsetByName(td, fieldName)
				fp := c.temp()
				c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", val, ", i64 ", xm.I(off)))
				lt := g.llType(vi.Type)
				if lt == "void" {
					lt = "ptr"
				}
				rv := c.temp()
				c.emit(xm.StringCat("  ", rv, " = load ", lt, ", ptr ", fp))
				sl := g.ensureDestSlot(vi)
				c.emit(xm.StringCat("  store ", lt, " ", rv, ", ptr ", sl.ptr))
			}
		}
		g.dropRef(val)
		return
	}
	// Positional destructuring from tuple (vector of boxes).
	for i, vi := range vars {
		sl := g.ensureDestSlot(vi)
		if vt != nil && vt.Kind == types.KindTuple {
			p := c.temp()
			c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", val, ", i64 ", xm.I(i), ")"))
			box := c.temp()
			c.emit(xm.StringCat("  ", box, " = load ptr, ptr ", p))
			un := g.unboxValue(box, vi.Type)
			if isRefType(vi.Type) {
				c.emit(xm.StringCat("  call void @xm_retain(ptr ", un, ")"))
			}
			lt := g.llType(vi.Type)
			c.emit(xm.StringCat("  store ", lt, " ", un, ", ptr ", sl.ptr))
		} else if vt != nil && (vt.Kind == types.KindVector || vt.Kind == types.KindArray) {
			p := c.temp()
			if vt.Kind == types.KindArray {
				c.emit(xm.StringCat("  ", p, " = call ptr @xm_array_get(ptr ", val, ", i64 ", xm.I(i), ")"))
			} else {
				c.emit(xm.StringCat("  ", p, " = call ptr @xm_vec_get(ptr ", val, ", i64 ", xm.I(i), ")"))
			}
			g.storeFromRuntime(p, sl, vi.Type)
		} else if td := typeDefOfType(vt); td != nil && i < len(td.AllFields) {
			off := g.fieldOffset(td, td.AllFields[i])
			fp := c.temp()
			c.emit(xm.StringCat("  ", fp, " = getelementptr inbounds i8, ptr ", val, ", i64 ", xm.I(off)))
			lt := g.llType(vi.Type)
			if lt == "void" {
				lt = "ptr"
			}
			rv := c.temp()
			c.emit(xm.StringCat("  ", rv, " = load ", lt, ", ptr ", fp))
			c.emit(xm.StringCat("  store ", lt, " ", rv, ", ptr ", sl.ptr))
		}
	}
	g.dropRef(val)
}

func (g *gen) ensureDestSlot(vi *checker.VarInfo) *slot {
	c := g.curFn
	if sl := c.locals[vi]; sl != nil {
		return sl
	}
	if sl := g.lookupSlot(vi.Name); sl != nil {
		c.locals[vi] = sl
		return sl
	}
	if vi.Global || vi.Static {
		sym := xm.StringCat("@", g.globalSym(vi))
		sl := &slot{name: vi.Name, ptr: sym, t: vi.Type}
		c.locals[vi] = sl
		c.names[vi.Name] = sl
		return sl
	}
	lt := g.llType(vi.Type)
	if lt == "void" {
		lt = "ptr"
	}
	ptr := c.temp()
	c.emit(xm.StringCat("  ", ptr, " = alloca ", lt))
	sl := &slot{name: vi.Name, ptr: ptr, t: vi.Type}
	c.locals[vi] = sl
	c.names[vi.Name] = sl
	return sl
}

func typeDefOfType(t *types.Type) *checker.TypeDef {
	if t == nil {
		return nil
	}
	if td, ok := t.DeclType.(*checker.TypeDef); ok {
		return td
	}
	return nil
}

var _ = strings.TrimSpace
