package codegen

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

func (g *gen) emitReflectMethod(x *ast.CallExpr, recv, name string, resT *types.Type) (string, *types.Type, bool) {
	c := g.curFn
	switch name {
	case "name":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_name(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.String, true
	case "kind":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_kind(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.String, true
	case "is_struct":
		return g.emitReflectBool(recv, "xm_reflect_is_struct"), types.Bool, true
	case "is_class":
		return g.emitReflectBool(recv, "xm_reflect_is_class"), types.Bool, true
	case "is_enum":
		return g.emitReflectBool(recv, "xm_reflect_is_enum"), types.Bool, true
	case "field_count":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_reflect_field_count(ptr ", recv, ")"))
		tr := c.temp()
		c.emit(xm.StringCat("  ", tr, " = trunc i64 ", r, " to i32"))
		g.dropRef(recv)
		return tr, types.I32, true
	case "fields":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_fields(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Vector(types.Unknown), true
	case "methods":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_methods(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Vector(types.Unknown), true
	case "members":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_members(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Vector(types.Unknown), true
	case "field", "method":
		arg := "null"
		if len(x.Args) > 0 {
			v, vt := g.expr(x.Args[0].Value)
			arg = g.convert(v, vt, types.String, x.Args[0].Value)
		}
		fn := "xm_reflect_field"
		if name == "method" {
			fn = "xm_reflect_method"
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @", fn, "(ptr ", recv, ", ptr ", arg, ")"))
		g.dropRef(recv)
		g.dropRef(arg)
		return r, types.Unknown, true
	case "create":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_create(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Unknown, true
	case "type":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_field_type(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Unknown, true
	case "get":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_field_get(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Unknown, true
	case "set":
		box := "null"
		if len(x.Args) > 0 {
			v, vt := g.expr(x.Args[0].Value)
			box = g.boxValue(v, vt)
		}
		c.emit(xm.StringCat("  call void @xm_reflect_field_set(ptr ", recv, ", ptr ", box, ")"))
		if box != "null" {
			g.dropRef(box)
		}
		g.dropRef(recv)
		return "", types.Void, true
	case "tag":
		arg := "null"
		if len(x.Args) > 0 {
			v, vt := g.expr(x.Args[0].Value)
			arg = g.convert(v, vt, types.String, x.Args[0].Value)
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_field_tag(ptr ", recv, ", ptr ", arg, ")"))
		g.dropRef(recv)
		g.dropRef(arg)
		return r, types.String, true
	case "has_decorator":
		arg := "null"
		if len(x.Args) > 0 {
			v, vt := g.expr(x.Args[0].Value)
			arg = g.convert(v, vt, types.String, x.Args[0].Value)
		}
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call i64 @xm_reflect_has_decorator(ptr ", recv, ", ptr ", arg, ")"))
		b := c.temp()
		c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
		g.dropRef(recv)
		g.dropRef(arg)
		return b, types.Bool, true
	case "value":
		r := c.temp()
		c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_member_value(ptr ", recv, ")"))
		g.dropRef(recv)
		return r, types.Unknown, true
	case "call":
		return g.emitReflectCall(x, recv, resT), types.Unknown, true
	}
	_ = resT
	return "", nil, false
}

func (g *gen) emitReflectBool(recv, fn string) string {
	c := g.curFn
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call i64 @", fn, "(ptr ", recv, ")"))
	b := c.temp()
	c.emit(xm.StringCat("  ", b, " = icmp ne i64 ", r, ", 0"))
	g.dropRef(recv)
	return b
}

func (g *gen) emitReflectCall(x *ast.CallExpr, recv string, resT *types.Type) string {
	c := g.curFn
	name := "null"
	if len(x.Args) > 0 {
		v, vt := g.expr(x.Args[0].Value)
		name = g.convert(v, vt, types.String, x.Args[0].Value)
	}
	vec := c.temp()
	c.emit(xm.StringCat("  ", vec, " = call ptr @xm_vec_new(i64 8, i64 1)"))
	for i := 1; i < len(x.Args); i++ {
		v, vt := g.expr(x.Args[i].Value)
		box := g.boxValue(v, vt)
		c.emit(xm.StringCat("  call void @xm_vec_push_ref(ptr ", vec, ", ptr ", box, ")"))
		if box != v {
			g.dropRef(box)
		} else {
			g.dropTmp(v, vt)
		}
	}
	r := c.temp()
	c.emit(xm.StringCat("  ", r, " = call ptr @xm_reflect_call(ptr ", recv, ", ptr ", name, ", ptr ", vec, ")"))
	g.dropRef(recv)
	g.dropRef(name)
	g.dropRef(vec)
	_ = resT
	return r
}

func (g *gen) reflectThunkName(td *checker.TypeDef, m *checker.FuncInfo) string {
	mod := g.modName(td.Mod)
	return xm.StringCat("xm_rthunk_", mod, "_", g.sanitize(td.Name), "_", xm.I(td.TypeID), "_", g.sanitize(m.Name), "_", xm.I(m.MethodID))
}

func (g *gen) emitReflectThunks() {
	for _, td := range g.info.Classes {
		if td == nil || (td.Kind != "class" && td.Kind != "struct") || len(td.TypeParams) > 0 {
			continue
		}
		for _, m := range td.AllMethods {
			if m == nil || m.IsCtor || m.IsDtor || m.IsStatic || m.Operator != "" || m.Decl == nil || m.Decl.Body == nil {
				continue
			}
			g.emitOneReflectThunk(td, m)
		}
	}
}

func (g *gen) emitOneReflectThunk(td *checker.TypeDef, m *checker.FuncInfo) {
	name := g.reflectThunkName(td, m)
	if g.thunks[name] {
		return
	}
	g.thunks[name] = true
	saved := g.curFn
	c := g.newFn(name, "ptr %this, ptr %args", []*types.Type{types.Pointer(types.Unknown), types.Vector(types.Unknown)}, types.Unknown)
	g.curFn = c
	parts := []string{"ptr %this"}
	for i, p := range m.Params {
		slot := c.temp()
		c.emit(xm.StringCat("  ", slot, " = call ptr @xm_vec_get(ptr %args, i64 ", xm.I(i), ")"))
		box := c.temp()
		c.emit(xm.StringCat("  ", box, " = load ptr, ptr ", slot))
		uv := g.unboxValue(box, p.Type)
		lt := g.llType(p.Type)
		if lt == "void" {
			lt = "ptr"
		}
		parts = append(parts, xm.StringCat(lt, " ", uv))
	}
	res := m.Result
	if res == nil || res.Kind == types.KindVoid {
		c.emit(xm.StringCat("  call void @", g.funcName(m), "(", strings.Join(parts, ", "), ")"))
		c.emit("  ret ptr null")
	} else {
		rv := c.temp()
		c.emit(xm.StringCat("  ", rv, " = call ", g.llType(res), " @", g.funcName(m), "(", strings.Join(parts, ", "), ")"))
		boxed := g.boxValue(rv, res)
		c.emit(xm.StringCat("  ret ptr ", boxed))
	}
	c.terminated = true
	g.curFn = saved
	g.bodies = append(g.bodies, c.build())
}

func (g *gen) emitReflectRegistrar(c *fnCtx, data *strings.Builder) {
	// Built-in scalar/container names so reflect(i32) / field.type().name() work.
	builtins := []struct {
		id   int64
		name string
		kind int64
	}{
		{2, "bool", 5}, {3, "i8", 5}, {4, "i16", 5}, {5, "i32", 5}, {6, "i64", 5},
		{7, "i128", 5}, {8, "u8", 5}, {9, "u16", 5}, {10, "u32", 5}, {11, "u64", 5},
		{12, "u128", 5}, {13, "byte", 5}, {14, "char", 5}, {15, "f64", 5}, {16, "string", 5},
		{17, "decimal", 5}, {18, "unknown", 5},
	}
	for _, b := range builtins {
		sym := g.cstrGlobal(data, xm.StringCat(".rbn_", b.name), b.name)
		c.emit(xm.StringCat("  call void @xm_reflect_register_type(i64 ", xm.I(b.id), ", ptr @", sym, ", i64 ", xm.I(b.kind), ")"))
	}
	for _, td := range g.info.Classes {
		if td == nil || len(td.TypeParams) > 0 {
			continue
		}
		kind := int64(1)
		switch td.Kind {
		case "struct":
			kind = 2
		case "interface":
			kind = 3
		case "enum":
			kind = 4
		}
		nsym := g.cstrGlobal(data, xm.StringCat(".rtn_", g.sanitize(td.Name), "_", xm.I(td.TypeID)), td.Name)
		c.emit(xm.StringCat("  call void @xm_reflect_register_type(i64 ", xm.I(td.TypeID), ", ptr @", nsym, ", i64 ", xm.I(kind), ")"))
		c.emit(xm.StringCat("  call void @xm_reflect_register_layout(i64 ", xm.I(td.TypeID), ", ptr @", g.typeInfoSym(td), ", i64 ", xm.I(g.slotBytes(td)), ")"))
		if td.Class != nil {
			for _, d := range td.Class.Decorators {
				dsym := g.cstrGlobal(data, xm.StringCat(".rdec_", g.sanitize(td.Name), "_", g.sanitize(d.Name)), d.Name)
				c.emit(xm.StringCat("  call void @xm_reflect_register_decorator(i64 ", xm.I(td.TypeID), ", ptr @", dsym, ")"))
			}
		}
		if td.Enum != nil {
			for _, d := range td.Enum.Decorators {
				dsym := g.cstrGlobal(data, xm.StringCat(".rdec_", g.sanitize(td.Name), "_", g.sanitize(d.Name)), d.Name)
				c.emit(xm.StringCat("  call void @xm_reflect_register_decorator(i64 ", xm.I(td.TypeID), ", ptr @", dsym, ")"))
			}
		}
		for _, f := range td.AllFields {
			if f == nil || f.Static {
				continue
			}
			ft := g.subst(f.Type)
			_, size := fieldLayout(ft)
			isRef := int64(0)
			if isRefType(ft) {
				isRef = 1
			}
			off := g.fieldOffset(td, f)
			fsym := g.cstrGlobal(data, xm.StringCat(".rfn_", g.sanitize(td.Name), "_", g.sanitize(f.Name), "_", xm.I(td.TypeID)), f.Name)
			c.emit(xm.StringCat("  call void @xm_reflect_register_field(i64 ", xm.I(td.TypeID), ", ptr @", fsym, ", i64 ", xm.I(runtimeTypeID(ft)), ", i64 ", xm.I(off), ", i64 ", xm.I(size), ", i64 ", xm.I(isRef), ")"))
			for k, v := range f.Tags {
				ks := g.cstrGlobal(data, xm.StringCat(".rtk_", g.sanitize(td.Name), "_", g.sanitize(f.Name), "_", g.sanitize(k)), k)
				vs := g.cstrGlobal(data, xm.StringCat(".rtv_", g.sanitize(td.Name), "_", g.sanitize(f.Name), "_", g.sanitize(k)), v)
				c.emit(xm.StringCat("  call void @xm_reflect_register_field_tag(i64 ", xm.I(td.TypeID), ", ptr @", fsym, ", ptr @", ks, ", ptr @", vs, ")"))
			}
		}
		for _, m := range td.AllMethods {
			if m == nil || m.IsCtor || m.IsDtor || m.IsStatic || m.Operator != "" || m.Decl == nil || m.Decl.Body == nil {
				continue
			}
			ms := g.cstrGlobal(data, xm.StringCat(".rmn_", g.sanitize(td.Name), "_", g.sanitize(m.Name), "_", xm.I(td.TypeID)), m.Name)
			thunk := g.reflectThunkName(td, m)
			c.emit(xm.StringCat("  call void @xm_reflect_register_method(i64 ", xm.I(td.TypeID), ", ptr @", ms, ", i64 ", xm.I(m.MethodID), ", ptr @", thunk, ")"))
		}
		for _, mem := range td.Members {
			ms := g.cstrGlobal(data, xm.StringCat(".rmem_", g.sanitize(td.Name), "_", g.sanitize(mem.Name)), mem.Name)
			c.emit(xm.StringCat("  call void @xm_reflect_register_member(i64 ", xm.I(td.TypeID), ", ptr @", ms, ", i64 ", xm.I(mem.Value), ")"))
		}
	}
	for _, td := range g.typeSpecs {
		if td == nil {
			continue
		}
		kind := int64(1)
		if td.Kind == "struct" {
			kind = 2
		}
		nsym := g.cstrGlobal(data, xm.StringCat(".rtn_", g.sanitize(td.Name), "_", xm.I(td.TypeID)), td.Name)
		c.emit(xm.StringCat("  call void @xm_reflect_register_type(i64 ", xm.I(td.TypeID), ", ptr @", nsym, ", i64 ", xm.I(kind), ")"))
		c.emit(xm.StringCat("  call void @xm_reflect_register_layout(i64 ", xm.I(td.TypeID), ", ptr @", g.typeInfoSym(td), ", i64 ", xm.I(g.slotBytes(td)), ")"))
		for _, f := range td.AllFields {
			if f == nil || f.Static {
				continue
			}
			ft := f.Type
			_, size := fieldLayout(ft)
			isRef := int64(0)
			if isRefType(ft) {
				isRef = 1
			}
			off := g.fieldOffset(td, f)
			fsym := g.cstrGlobal(data, xm.StringCat(".rfn_", g.sanitize(td.Name), "_", g.sanitize(f.Name), "_", xm.I(td.TypeID)), f.Name)
			c.emit(xm.StringCat("  call void @xm_reflect_register_field(i64 ", xm.I(td.TypeID), ", ptr @", fsym, ", i64 ", xm.I(runtimeTypeID(ft)), ", i64 ", xm.I(off), ", i64 ", xm.I(size), ", i64 ", xm.I(isRef), ")"))
		}
	}
}

func (g *gen) cstrGlobal(data *strings.Builder, sym, s string) string {
	bytes := llEscapeBytes(s) + "\\00"
	data.WriteString(xm.StringCat("@", sym, " = private unnamed_addr constant [", xm.I(len(s)+1), " x i8] c\"", bytes, "\", align 1\n"))
	return sym
}

var _ = ast.Walk
