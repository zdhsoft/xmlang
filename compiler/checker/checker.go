package checker

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Check runs semantic analysis over all modules loaded by the loader and
// returns the annotation table consumed by the code generator.
func Check(l *loader.Loader, list *diag.List) *Info {
	if list == nil {
		list = l.Diag
	}
	c := &Checker{
		L:            l,
		Diag:         list,
		Info:         newInfo(list),
		mods:         map[*loader.Module]*ModuleInfo{},
		pathMods:     map[string]*ModuleInfo{},
		builtinTypes: map[string]*TypeDef{},
		methIDs:      map[string]int64{"to_string": 1, "code": 2, "message": 3, "name": 4},
		methNext:     4,
		typeInst:     map[string]*types.Type{},
		checked:      map[*FuncInfo]bool{},
	}
	if l != nil && l.Proc != nil {
		c.Info.Features = l.Proc.Features()
	}
	c.run()
	return c.Info
}

// CheckFile is a convenience wrapper that runs the full pipeline on a single
// source file (used by tests and by `xmcpp check`).
func CheckFile(path string) (*loader.Module, *Info) {
	list := &diag.List{}
	l := loader.New(loader.Options{}, list)
	m := l.LoadEntry(path)
	if m == nil {
		return nil, nil
	}
	info := Check(l, list)
	return m, info
}

// Checker holds the state of one semantic analysis run.
type Checker struct {
	L    *loader.Loader
	Diag *diag.List
	Info *Info

	mods         map[*loader.Module]*ModuleInfo
	pathMods     map[string]*ModuleInfo
	builtinTypes map[string]*TypeDef
	methIDs      map[string]int64
	methNext     int64
	checked      map[*FuncInfo]bool

	typeInst   map[string]*types.Type
	typeParams map[string]*types.Type // active type parameter bindings
	curTypeArgs map[string]*types.Type // active generic type arguments binding
	genericSubst map[string]*types.Type // active type param -> concrete type mapping for body rechecking
	preludeMod *ModuleInfo

	mod         *ModuleInfo
	file        *ast.File
	curType     *TypeDef
	curFunc     *FuncInfo
	curBlock    *BlockScope
	thisVar     *VarInfo
	asyncOK     bool
	inCatch     bool
	loop        int
	switchL     int
	inInit      bool
	deferCount  int
	lambdaStack int
}

// BlockScope is a lexical scope for local variables.
type BlockScope struct {
	Parent    *BlockScope
	Vars      map[string]*VarInfo
	IsFunc    bool
	Label     string
	Breakable bool // explicit `{ ... }` or loop body: valid target for `out`
	BreakOnly bool // loop body / switch: valid target for `break` but not `out`
}

func (s *BlockScope) lookup(name string) *VarInfo {
	for b := s; b != nil; b = b.Parent {
		if v, ok := b.Vars[name]; ok {
			return v
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Top-level driver
// ---------------------------------------------------------------------------

func (c *Checker) run() {
	// 1. Build module table in dependency order.
	for i, lm := range c.L.AllModules() {
		mi := &ModuleInfo{
			Name:     lm.Name,
			Path:     lm.Path,
			File:     lm.File,
			LM:       lm,
			IsStdlib: lm.IsStdlib,
			IsEntry:  lm.IsEntry,
			Types:    map[string]*TypeDef{},
			Funcs:    map[string][]*FuncInfo{},
			Globals:  map[string]*VarInfo{},
			Aliases:  map[string]*ModuleInfo{},
			Selects:  map[string]*Sym{},
			Exports:  map[string]*Sym{},
			Order:    i,
		}
		if lm == c.L.PreludeModule() {
			mi.IsPrelude = true
		}
		c.mods[lm] = mi
		c.pathMods[lm.Path] = mi
		c.Info.Modules = append(c.Info.Modules, mi)
		if lm.IsEntry {
			c.Info.Entry = mi
		}
	}
	c.initBuiltinTypes()

	// 2. Register declarations in every module.
	for _, mi := range c.Info.Modules {
		c.declareModule(mi)
	}
	// 3. Resolve signatures that reference types from other modules.
	for _, mi := range c.Info.Modules {
		c.resolveModuleTypes(mi)
	}
	// 4. Settle class layouts and method tables.
	c.settleLayouts()
	// 5. Resolve imports / exports.
	for _, mi := range c.Info.Modules {
		c.resolveImports(mi)
	}
	// 6. Check bodies (globals, field defaults, functions, methods).
	for _, mi := range c.Info.Modules {
		c.checkModule(mi)
	}
	// 7. Re-validate call sites that depended on imported types now resolved.
	for _, mi := range c.Info.Modules {
		c.checkModuleBodies(mi)
	}
	c.checkMain()
	c.recheckGenericInstantiations()
}

func (c *Checker) initBuiltinTypes() {
	c.builtinTypes["error"] = &TypeDef{
		Kind:         "interface",
		Name:         "error",
		Sem:          types.Error,
		OwnMethods:   []*FuncInfo{{Name: "code", Params: nil, Result: types.I32, MethodID: 2}, {Name: "message", Result: types.String, MethodID: 3}},
		Methods:      map[string][]*FuncInfo{},
		StaticFields: map[string]*VarInfo{},
	}
	c.builtinTypes["error"].Methods["code"] = []*FuncInfo{c.builtinTypes["error"].OwnMethods[0]}
	c.builtinTypes["error"].Methods["message"] = []*FuncInfo{c.builtinTypes["error"].OwnMethods[1]}
	for _, m := range c.builtinTypes["error"].OwnMethods {
		m.Receiver = c.builtinTypes["error"]
	}
	types.Error.DeclType = c.builtinTypes["error"]
}

// ---------------------------------------------------------------------------
// Phase A: declaration registration (names and kinds only)
// ---------------------------------------------------------------------------

func (c *Checker) declareModule(mi *ModuleInfo) {
	c.mod = mi
	c.file = mi.File
	// First register types in this file so that out-of-class member
	// definitions can refer to a class declared anywhere in the same file.
	for _, d := range mi.File.Decls {
		switch x := d.(type) {
		case *ast.ClassDecl:
			c.declareClass(mi, x)
		case *ast.EnumDecl:
			c.declareEnum(mi, x)
		case *ast.TypeAliasDecl:
			c.declareAlias(mi, x)
		}
	}
	for _, d := range mi.File.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Receiver != "" {
				c.declareOutOfClassFunc(mi, x)
				continue
			}
			c.declareFunc(mi, nil, x)
		case *ast.VarDecl:
			c.declareGlobal(mi, x)
		}
	}
}

// sameSourceFile reports whether two source positions belong to the same file.
func sameSourceFile(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// typeRefKey renders a syntactic type reference into a canonical key used to
// match out-of-class definitions against their in-class declarations.
func typeRefKey(t *ast.TypeRef) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case ast.TypePointer:
		return typeRefKey(t.Elem) + "*"
	case ast.TypeOptional:
		return typeRefKey(t.Elem) + "?"
	case ast.TypeTuple:
		var parts []string
		for _, a := range t.Args {
			parts = append(parts, typeRefKey(a))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case ast.TypeFunc:
		var ps []string
		for _, p := range t.ParamTypes {
			ps = append(ps, typeRefKey(p))
		}
		return "(" + strings.Join(ps, ",") + ")->" + typeRefKey(t.Result)
	}
	s := t.Name
	if len(t.Args) > 0 {
		var parts []string
		for _, a := range t.Args {
			parts = append(parts, typeRefKey(a))
		}
		s += "<" + strings.Join(parts, ",") + ">"
	}
	if t.Ptr {
		s += "*"
	}
	if t.Optional {
		s += "?"
	}
	return s
}

func sameRawParams(a, b *ast.FuncDecl) bool {
	if len(a.Params) != len(b.Params) {
		return false
	}
	for i := range a.Params {
		if a.Params[i].Variadic != b.Params[i].Variadic {
			return false
		}
		if typeRefKey(a.Params[i].Type) != typeRefKey(b.Params[i].Type) {
			return false
		}
	}
	return true
}

func outOfClassDisplayName(d *ast.FuncDecl) string {
	switch {
	case d.IsDtor:
		return d.Receiver + "::~" + d.Receiver
	case d.IsCtor:
		return d.Receiver + "::" + d.Receiver
	case d.Operator != "":
		return d.Receiver + "::operator" + d.Operator
	default:
		return d.Receiver + "::" + d.Name
	}
}

// memberNameExists reports whether the class declares any member with the same
// name/operator as d, regardless of signature.
func (c *Checker) memberNameExists(td *TypeDef, d *ast.FuncDecl) bool {
	if d.IsDtor {
		return td.Dtor != nil
	}
	if d.IsCtor {
		return len(td.Ctors) > 0
	}
	for _, m := range td.OwnMethods {
		if d.Operator != "" {
			if m.Operator == d.Operator {
				return true
			}
		} else if m.Operator == "" && m.Name == d.Name {
			return true
		}
	}
	return false
}

// findClassDeclElsewhere searches other modules for a class declaration named
// name, so cross-file out-of-class implementations can be diagnosed precisely.
func (c *Checker) findClassDeclElsewhere(mi *ModuleInfo, name string) *ast.ClassDecl {
	for _, om := range c.Info.Modules {
		if om == mi || om.File == nil {
			continue
		}
		for _, d := range om.File.Decls {
			if cd, ok := d.(*ast.ClassDecl); ok && cd.Name == name {
				return cd
			}
		}
	}
	return nil
}

// matchMemberForOutOfClass finds the in-class declaration matching an
// out-of-class member definition by name, parameter types and return type.
func (c *Checker) matchMemberForOutOfClass(td *TypeDef, d *ast.FuncDecl) *FuncInfo {
	var cands []*FuncInfo
	switch {
	case d.IsDtor:
		if td.Dtor != nil {
			cands = append(cands, td.Dtor)
		}
	case d.IsCtor:
		cands = append(cands, td.Ctors...)
	default:
		for _, m := range td.OwnMethods {
			if m == nil || m.IsCtor || m.IsDtor {
				continue
			}
			if d.Operator != "" {
				if m.Operator != d.Operator {
					continue
				}
			} else if m.Operator != "" || m.Name != d.Name {
				continue
			}
			cands = append(cands, m)
		}
	}
	for _, cand := range cands {
		if !sameRawParams(cand.Decl, d) {
			continue
		}
		if !d.IsCtor && !d.IsDtor && typeRefKey(cand.Decl.ReturnType) != typeRefKey(d.ReturnType) {
			continue
		}
		return cand
	}
	return nil
}

// declareOutOfClassFunc binds an out-of-class member definition
// (`T C::f(...) { ... }`, `C::C(...)`, `C::~C()`, `T C::operator+(...)`) to
// the matching declaration inside its class. The class must be declared in the
// same source file.
func (c *Checker) declareOutOfClassFunc(mi *ModuleInfo, d *ast.FuncDecl) {
	disp := outOfClassDisplayName(d)
	td := mi.Types[d.Receiver]
	if td == nil || td.Class == nil {
		if cd := c.findClassDeclElsewhere(mi, d.Receiver); cd != nil {
			c.diagAt(d, "out-of-class implementation of %q must be in the same file as class %q", disp, d.Receiver)
			return
		}
		c.diagAt(d, "cannot implement member of unknown class %q", d.Receiver)
		return
	}
	if td.Kind == "struct" && d.IsDtor {
		c.diagAt(d, "struct %q cannot declare a destructor", d.Receiver)
		return
	}
	if td.Kind == "interface" {
		c.diagAt(d, "interface %q cannot have out-of-class method implementations", d.Receiver)
		return
	}
	if td.Mod != mi || !sameSourceFile(td.Class.Span().Start.File, d.Span().Start.File) {
		c.diagAt(d, "out-of-class implementation of %q must be in the same file as class %q", disp, d.Receiver)
		return
	}
	if d.Body == nil {
		c.diagAt(d, "out-of-class declaration of %q requires a body", disp)
		return
	}
	cand := c.matchMemberForOutOfClass(td, d)
	if cand == nil {
		if c.memberNameExists(td, d) {
			c.diagAt(d, "out-of-class definition of %q does not match any declaration in class %q", disp, d.Receiver)
		} else {
			c.diagAt(d, "class %q has no member named %q to implement", d.Receiver, strings.TrimPrefix(disp, d.Receiver+"::"))
		}
		return
	}
	if cand.Decl.ConstMethod != d.ConstMethod {
		c.diagAt(d, "out-of-class definition of %q does not match its declaration in class %q", disp, d.Receiver)
		return
	}
	if cand.Decl.Body != nil {
		c.diagAt(d, "redefinition of %q", disp)
		return
	}
	// Bind the out-of-class body and initializer list onto the in-class
	// declaration so body checking, `this` binding and code generation treat
	// it exactly like an inline-defined member.
	cand.Decl.Body = d.Body
	cand.Decl.InitList = d.InitList
	cand.Decl.Params = d.Params
	cand.IsForward = false
	c.Info.Funcs[d] = cand
	// Clear the top-level copy so AST walks (monomorphization, lambda
	// collection) only visit the linked body once through the class.
	d.Body = nil
	d.InitList = nil
}

func (c *Checker) declareAlias(mi *ModuleInfo, d *ast.TypeAliasDecl) {
	td := &TypeDef{Kind: "alias", Name: d.Name, Mod: mi, Export: d.Export}
	mi.Types[d.Name] = td
	if d.Export {
		mi.Exports[d.Name] = &Sym{Kind: SymType, TypeDef: td, Name: d.Name}
	}
}

func (c *Checker) declareEnum(mi *ModuleInfo, d *ast.EnumDecl) {
	td := &TypeDef{
		Kind:         "enum",
		Name:         d.Name,
		Mod:          mi,
		Enum:         d,
		TypeID:       int64(len(c.Info.Classes) + 100),
		Methods:      map[string][]*FuncInfo{},
		StaticFields: map[string]*VarInfo{},
		EnumValues:   map[string]*EnumMember{},
		Underlying:   types.I32,
		Export:       d.Export,
	}
	td.Sem = &types.Type{Kind: types.KindEnum, Name: d.Name, EnumDecl: d, DeclType: td}
	mi.Types[d.Name] = td
	c.Info.Classes = append(c.Info.Classes, td)
	if d.Export {
		mi.Exports[d.Name] = &Sym{Kind: SymType, TypeDef: td, Name: d.Name}
	}
}

func (c *Checker) declareClass(mi *ModuleInfo, d *ast.ClassDecl) {
	kind := d.Kind
	if kind == "" {
		kind = "class"
	}
	td := &TypeDef{
		Kind:         kind,
		Name:         d.Name,
		Mod:          mi,
		Class:        d,
		TypeParams:   d.TypeParams,
		Where:        d.Where,
		TypeID:       int64(len(c.Info.Classes) + 100),
		Methods:      map[string][]*FuncInfo{},
		StaticFields: map[string]*VarInfo{},
		Export:       d.Export,
		Final:        d.Final,
	}
	semKind := types.KindClass
	switch kind {
	case "struct":
		semKind = types.KindStruct
	case "interface":
		semKind = types.KindInterface
	}
	td.Sem = &types.Type{Kind: semKind, Name: d.Name, Decl: d, DeclType: td}
	mi.Types[d.Name] = td
	c.Info.Classes = append(c.Info.Classes, td)
	if d.Export {
		mi.Exports[d.Name] = &Sym{Kind: SymType, TypeDef: td, Name: d.Name}
	}
	if kind == "struct" {
		if d.Destructor != nil {
			c.Diag.Errorf(mi.Path, d.Span().Start.Line, d.Span().Start.Col, "struct %q cannot declare a destructor", d.Name)
		}
		if d.BaseClass != nil || len(d.Interfaces) > 0 {
			c.Diag.Errorf(mi.Path, d.Span().Start.Line, d.Span().Start.Col, "struct %q cannot have inheritance or implement interfaces", d.Name)
		}
		for _, m := range d.Methods {
			if m.Virtual || m.Override || m.Final {
				c.Diag.Errorf(mi.Path, m.Span().Start.Line, m.Span().Start.Col, "struct %q member function %q cannot be virtual, override or final", d.Name, m.Name)
			}
		}
	}
	if kind == "interface" {
		if len(d.Fields) > 0 || len(d.Constructors) > 0 || d.Destructor != nil {
			c.Diag.Errorf(mi.Path, d.Span().Start.Line, d.Span().Start.Col, "interface %q cannot declare fields, constructors or destructors", d.Name)
		}
		for _, m := range d.Methods {
			if m.Body != nil {
				c.Diag.Errorf(mi.Path, m.Span().Start.Line, m.Span().Start.Col, "interface %q method %q cannot have a body", d.Name, m.Name)
			}
		}
	}
	for _, m := range d.Methods {
		c.declareFunc(mi, td, m)
	}
	for _, ct := range d.Constructors {
		fi := c.declareFunc(mi, td, ct)
		fi.IsCtor = true
		td.Ctors = append(td.Ctors, fi)
	}
	if d.Destructor != nil {
		fi := c.declareFunc(mi, td, d.Destructor)
		fi.IsDtor = true
		td.Dtor = fi
	}
}

func (c *Checker) internMethodID(name string) int64 {
	if id, ok := c.methIDs[name]; ok {
		return id
	}
	c.methNext++
	c.methIDs[name] = c.methNext
	return c.methNext
}

func (c *Checker) declareFunc(mi *ModuleInfo, recv *TypeDef, d *ast.FuncDecl) *FuncInfo {
	fi := &FuncInfo{
		Name:       d.Name,
		Decl:       d,
		Mod:        mi,
		Receiver:   recv,
		IsCtor:     d.IsCtor || d.Name == recvClassName(recv, d),
		IsDtor:     d.IsDtor || d.DestructorNm != "",
		IsStatic:   d.Static,
		IsAsync:    d.Async,
		IsExtern:   d.Extern,
		Export:     d.Export,
		Access:     d.Access,
		IsForward:  d.Forward || (d.Body == nil && !d.Extern),
		Operator:   d.Operator,
		Builtin:    d.Builtin,
		TypeParams: d.TypeParams,
	}
	if recv != nil && fi.Access == "" {
		fi.Access = "public"
	}
	if fi.Access == "" {
		fi.Access = "public"
	}
	if recv != nil {
		fi.MethodID = c.internMethodID(d.Name)
		recv.OwnMethods = append(recv.OwnMethods, fi)
		key := d.Name
		if d.Operator != "" || (strings.HasPrefix(d.Name, "operator") && d.Name != "operator+") {
			// The parser may set Operator separately or prefix Name.
		}
		if d.Operator != "" {
			key = "operator" + d.Operator
			fi.Operator = d.Operator
		}
		recv.Methods[key] = append(recv.Methods[key], fi)
		if strings.HasPrefix(key, "operator") && key != "operator" {
			recv.Methods[key] = append(recv.Methods[key], fi)
		}
	} else {
		key := d.Name
		if d.Operator != "" {
			key = "operator" + d.Operator
		}
		mi.Funcs[key] = append(mi.Funcs[key], fi)
		if d.Export {
			mi.Exports[key] = &Sym{Kind: SymFunc, Func: fi, Funcs: mi.Funcs[key], Name: key}
		}
	}
	c.Info.Funcs[d] = fi
	c.Info.AllFuncs = append(c.Info.AllFuncs, fi)
	return fi
}

func recvClassName(recv *TypeDef, d *ast.FuncDecl) string {
	if recv == nil || d == nil || d.Name == "" {
		return ""
	}
	if d.IsCtor {
		return recv.Name
	}
	return ""
}

func (c *Checker) declareGlobal(mi *ModuleInfo, d *ast.VarDecl) {
	vi := &VarInfo{Name: d.Name, Decl: d, Const: d.Const, Global: true, Mod: mi, Static: d.Static}
	mi.Globals[d.Name] = vi
	mi.GlobalOrd = append(mi.GlobalOrd, vi)
	mi.GlobalInits = append(mi.GlobalInits, vi)
	c.Info.Vars[d] = vi
	if d.Export {
		mi.Exports[d.Name] = &Sym{Kind: SymVar, Var: vi, Name: d.Name}
	}
}

// hasTypeParamName reports whether a type reference mentions any of names.
func hasTypeParamName(ref *ast.TypeRef, names map[string]bool) bool {
	if ref == nil {
		return false
	}
	if ref.Kind == ast.TypeNamed && names[ref.Name] {
		return true
	}
	if hasTypeParamName(ref.Elem, names) {
		return true
	}
	for _, a := range ref.Args {
		if hasTypeParamName(a, names) {
			return true
		}
	}
	for _, a := range ref.ParamTypes {
		if hasTypeParamName(a, names) {
			return true
		}
	}
	return hasTypeParamName(ref.Result, names)
}

func typeParamNames(ps []ast.TypeParam) map[string]bool {
	if len(ps) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, p := range ps {
		m[p.Name] = true
	}
	return m
}

// ---------------------------------------------------------------------------
// Phase B: type resolution
// ---------------------------------------------------------------------------

func (c *Checker) resolveModuleTypes(mi *ModuleInfo) {
	c.mod = mi
	c.file = mi.File
	for _, d := range mi.File.Decls {
		switch x := d.(type) {
		case *ast.ClassDecl:
			td := mi.Types[x.Name]
			if td == nil {
				continue
			}
			if len(td.TypeParams) > 0 {
				for _, f := range x.Fields {
					ft := c.resolveTypeRefGeneric(mi, f.Type, td.TypeParams)
					fi := &FieldInfo{Name: f.Name, Type: ft, Access: f.Access, Decl: f, Owner: td, Tags: f.Tags, Decorators: f.Decorators, Static: f.Static}
					td.OwnFields = append(td.OwnFields, fi)
					c.Info.Fields[f] = fi
				}
				for _, sf := range x.StaticFields {
					ft := c.resolveTypeRefGeneric(mi, sf.Type, td.TypeParams)
					vi := &VarInfo{Name: sf.Name, Type: ft, Init: sf.Init, Const: sf.Const, Global: true, Mod: mi, Static: true, Access: sf.Access, Owner: td}
					td.StaticFields[sf.Name] = vi
					td.StaticOrd = append(td.StaticOrd, vi)
					c.Info.StaticVars[sf] = vi
				}
				for _, m := range x.Methods {
					c.resolveFuncSig(mi, td, m, td.TypeParams)
				}
				for _, m := range x.Constructors {
					c.resolveFuncSig(mi, td, m, td.TypeParams)
				}
				if x.Destructor != nil {
					c.resolveFuncSig(mi, td, x.Destructor, td.TypeParams)
				}
				continue
			}
			for _, f := range x.Fields {
				ft := c.resolveTypeRefIn(mi, f.Type)
				fi := &FieldInfo{Name: f.Name, Type: ft, Access: f.Access, Decl: f, Owner: td, Tags: f.Tags, Decorators: f.Decorators, Static: f.Static}
				td.OwnFields = append(td.OwnFields, fi)
				c.Info.Fields[f] = fi
			}
			for _, sf := range x.StaticFields {
				ft := c.resolveTypeRefIn(mi, sf.Type)
				vi := &VarInfo{Name: sf.Name, Type: ft, Init: sf.Init, Const: sf.Const, Global: true, Mod: mi, Static: true, Access: sf.Access, Owner: td}
				td.StaticFields[sf.Name] = vi
				td.StaticOrd = append(td.StaticOrd, vi)
				c.Info.StaticVars[sf] = vi
			}
			for _, m := range x.Methods {
				c.resolveFuncSig(mi, td, m, nil)
			}
			for _, m := range x.Constructors {
				c.resolveFuncSig(mi, td, m, nil)
			}
			if x.Destructor != nil {
				c.resolveFuncSig(mi, td, x.Destructor, nil)
			}
		case *ast.FuncDecl:
			// Out-of-class member definitions are bound to the class member's
			// FuncInfo and resolved as part of the class above.
			if fi := c.Info.Funcs[x]; fi != nil && fi.Decl != nil && fi.Decl != x {
				continue
			}
			c.resolveFuncSig(mi, nil, x, x.TypeParams)
		case *ast.VarDecl:
			vi := mi.Globals[x.Name]
			if vi == nil {
				continue
			}
			if x.Type != nil && !x.Auto {
				vi.Type = c.resolveTypeRefIn(mi, x.Type)
			}
		case *ast.EnumDecl:
			td := mi.Types[x.Name]
			if td != nil && x.Underlying != nil {
				if u := c.resolveTypeRefIn(mi, x.Underlying); u != nil && u.IsInteger() {
					td.Underlying = u
				}
			}
		case *ast.TypeAliasDecl:
			td := mi.Types[x.Name]
			t := c.resolveTypeRefIn(mi, x.Target)
			td.AliasTarget = t
			td.Sem = t
			c.Info.TypeAliases[x] = t
		}
	}
	for _, d := range mi.File.Decls {
		if ed, ok := d.(*ast.EnumDecl); ok {
			c.fillEnumMembers(mi, mi.Types[ed.Name], ed)
		}
	}
}

// resolveTypeRefGeneric resolves a type in a generic declaration, replacing
// type parameters with synthetic type-variable types.
func (c *Checker) resolveTypeRefGeneric(mi *ModuleInfo, ref *ast.TypeRef, tps []ast.TypeParam) *types.Type {
	if ref == nil {
		return types.Unknown
	}
	if ref.Kind == ast.TypeNamed && len(ref.Args) == 0 && len(tps) > 0 {
		for _, tp := range tps {
			if tp.Name == ref.Name {
				return &types.Type{Kind: types.KindUnknown, Name: "#" + ref.Name}
			}
		}
	}
	if ref.Kind == ast.TypePointer {
		return types.Pointer(c.resolveTypeRefGeneric(mi, ref.Elem, tps))
	}
	if ref.Kind == ast.TypeOptional {
		return types.Optional(c.resolveTypeRefGeneric(mi, ref.Elem, tps))
	}
	if hasTypeParamName(ref, typeParamNames(tps)) {
		var args []*types.Type
		for _, a := range ref.Args {
			args = append(args, c.resolveTypeRefGeneric(mi, a, tps))
		}
		if len(args) > 0 {
			return c.namedGeneric(mi, ref.Name, args, ref)
		}
	}
	return c.resolveTypeRefIn(mi, ref)
}

func (c *Checker) namedGeneric(mi *ModuleInfo, name string, args []*types.Type, ref *ast.TypeRef) *types.Type {
	switch name {
	case "vector":
		if len(args) == 1 {
			return types.Vector(args[0])
		}
	case "array":
		if len(args) >= 1 {
			n := 0
			if ref != nil && len(ref.Args) >= 2 {
				for _, ch := range ref.Args[1].Name {
					if ch >= '0' && ch <= '9' {
						n = n*10 + int(ch-'0')
					}
				}
			}
			return types.Array(args[0], n)
		}
	case "map":
		if len(args) == 2 {
			return types.Map(args[0], args[1])
		}
	case "set":
		if len(args) == 1 {
			return types.Set(args[0])
		}
	case "optional":
		if len(args) == 1 {
			return types.Optional(args[0])
		}
	case "Promise":
		if len(args) == 1 {
			return types.Promise(args[0])
		}
	}
	if td := c.lookupTypeDef(mi, name); td != nil {
		return &types.Type{Kind: td.Sem.Kind, Name: td.Name, Args: args, Decl: td.Class, DeclType: td, GenericOf: td.Name}
	}
	return types.Unknown
}

func (c *Checker) resolveFuncSig(mi *ModuleInfo, td *TypeDef, d *ast.FuncDecl, tps []ast.TypeParam) {
	fi := c.Info.Funcs[d]
	if fi == nil {
		return
	}
	c.mod = mi
	if len(tps) == 0 && len(d.TypeParams) > 0 {
		tps = d.TypeParams
	}
	fi.Params = fi.Params[:0]
	for _, p := range d.Params {
		var pt *types.Type
		if len(tps) > 0 {
			pt = c.resolveTypeRefGeneric(mi, p.Type, tps)
		} else {
			pt = c.resolveTypeRefIn(mi, p.Type)
		}
		pi := ParamInfo{Name: p.Name, Variadic: p.Variadic}
		if p.Variadic {
			if pt == nil {
				pt = types.Unknown
			}
			pi.ElemType = pt
			pi.Type = types.Vector(pt)
			fi.Variadic = true
		} else {
			if pt == nil {
				pt = types.Unknown
			}
			pi.Type = pt
		}
		fi.Params = append(fi.Params, pi)
	}
	if d.IsCtor || d.IsDtor {
		fi.Result = types.Void
	} else if len(d.TypeParams) > 0 {
		if d.ReturnType != nil {
			fi.Result = c.resolveTypeRefGeneric(mi, d.ReturnType, d.TypeParams)
		} else {
			fi.Result = types.Void
		}
	} else if len(tps) > 0 {
		if d.ReturnType != nil {
			fi.Result = c.resolveTypeRefGeneric(mi, d.ReturnType, tps)
		} else {
			fi.Result = types.Void
		}
	} else if d.ReturnType != nil {
		fi.Result = c.resolveTypeRefIn(mi, d.ReturnType)
	} else {
		fi.Result = types.Void
	}
	// An async function's declared return type is the Promise's element type;
	// callers receive Promise<T> and await yields T.
	if d.Async && fi.Result != nil && fi.Result.Kind != types.KindPromise {
		if fi.Result.Kind == types.KindVoid {
			fi.Result = types.Promise(types.Void)
		} else {
			fi.Result = types.Promise(fi.Result)
		}
	}
}

func (c *Checker) fillEnumMembers(mi *ModuleInfo, td *TypeDef, d *ast.EnumDecl) {
	if td == nil {
		return
	}
	next := int64(0)
	used := map[int64]bool{}
	for i, m := range d.Members {
		val := next
		if m.Value != nil {
			if v, ok := c.constInt(m.Value); ok {
				val = v
			} else {
				c.Diag.Errorf(mi.Path, m.Span().Start.Line, m.Span().Start.Col, "enum member %q value must be a constant integer", m.Name)
			}
		}
		if used[val] {
			c.Diag.Errorf(mi.Path, m.Span().Start.Line, m.Span().Start.Col, "duplicate enum value %d for member %q", val, m.Name)
		}
		used[val] = true
		em := &EnumMember{Name: m.Name, Value: val, Index: i, Owner: td}
		td.Members = append(td.Members, em)
		td.EnumValues[m.Name] = em
		next = val + 1
	}
}

// ---------------------------------------------------------------------------
// Type reference resolution
// ---------------------------------------------------------------------------

func (c *Checker) resolveTypeRefIn(mi *ModuleInfo, ref *ast.TypeRef) *types.Type {
	if ref == nil {
		return types.Unknown
	}
	if ref.Kind == ast.TypeNamed && len(ref.Args) == 0 && c.typeParams != nil {
		if t, ok := c.typeParams[ref.Name]; ok {
			return t
		}
	}
	return types.FromTypeRef(ref, func(name string, args []*types.Type) *types.Type {
		if len(args) == 0 && c.typeParams != nil {
			if t, ok := c.typeParams[name]; ok {
				return t
			}
		}
		return c.namedType(mi, name, args, ref)
	}, c.Diag, mi.Path)
}

func (c *Checker) lookupTypeDef(mi *ModuleInfo, name string) *TypeDef {
	if td, ok := mi.Types[name]; ok {
		return td
	}
	if td, ok := c.builtinTypes[name]; ok {
		return td
	}
	if sym, ok := mi.Selects[name]; ok && sym.Kind == SymType {
		return sym.TypeDef
	}
	if strings.Contains(name, ".") || strings.Contains(name, "::") {
		segs := splitQualified(name)
		if md, ok := c.resolveModuleChain(mi, segs[:len(segs)-1]); ok {
			if td, ok := md.Types[segs[len(segs)-1]]; ok {
				return td
			}
		}
	}
	for _, b := range mi.LM.ImportMap {
		md := c.modOf(b.Target)
		if md == nil || md == mi {
			continue
		}
		if td, ok := md.Types[name]; ok && td.Export {
			return td
		}
	}
	return nil
}

func (c *Checker) namedType(mi *ModuleInfo, name string, args []*types.Type, ref *ast.TypeRef) *types.Type {
	if _, bad := types.DeprecatedIntegerNames[name]; bad {
		c.Diag.Errorf(mi.Path, ref.Span().Start.Line, ref.Span().Start.Col, "unknown type %q: xmcpp has no generic int/uint; use fixed-width types such as i32 or u32", name)
		return types.Unknown
	}
	td := c.lookupTypeDef(mi, name)
	if td == nil {
		c.Diag.Errorf(mi.Path, ref.Span().Start.Line, ref.Span().Start.Col, "unknown type %q", name)
		return types.Unknown
	}
	if td.Kind == "alias" {
		if td.AliasTarget != nil {
			return td.AliasTarget
		}
		if td.Mod != nil && td.Mod.File != nil {
			for _, d := range td.Mod.File.Decls {
				if ta, ok := d.(*ast.TypeAliasDecl); ok && ta.Name == td.Name {
					t := c.resolveTypeRefIn(td.Mod, ta.Target)
					td.AliasTarget = t
					td.Sem = t
					c.Info.TypeAliases[ta] = t
					return t
				}
			}
		}
		return types.Unknown
	}
	if len(td.TypeParams) > 0 && len(args) > 0 {
		key := td.Name
		if td.Mod != nil {
			key = td.Mod.Name + "." + td.Name
		}
		for _, a := range args {
			key = xm.StringCat(key, "<", a.String(), ">")
		}
		if t, ok := c.typeInst[key]; ok {
			return t
		}
		inst := &types.Type{Kind: td.Sem.Kind, Name: td.Name, Args: args, Decl: td.Class, DeclType: td, GenericOf: td.Name}
		c.instantiateFields(td, inst, args)
		c.typeInst[key] = inst
		return inst
	}
	return td.Sem
}

func (c *Checker) instantiateFields(td *TypeDef, inst *types.Type, args []*types.Type) {
	if len(td.TypeParams) != len(args) {
		return
	}
	subst := map[string]*types.Type{}
	for i, tp := range td.TypeParams {
		subst[tp.Name] = args[i]
	}
	for i, f := range td.OwnFields {
		ft := substituteTypeVars(f.Type, subst)
		inst.Fields = append(inst.Fields, &types.Field{Name: f.Name, Type: ft, Access: f.Access, Tags: f.Tags, Decl: f.Decl, Index: i})
	}
}

func substituteTypeVars(t *types.Type, subst map[string]*types.Type) *types.Type {
	if t == nil {
		return types.Unknown
	}
	if t.Kind == types.KindUnknown && strings.HasPrefix(t.Name, "#") {
		if r, ok := subst[strings.TrimPrefix(t.Name, "#")]; ok {
			return r
		}
		return types.Unknown
	}
	switch t.Kind {
	case types.KindPointer:
		return types.Pointer(substituteTypeVars(t.Elem, subst))
	case types.KindVector:
		return types.Vector(substituteTypeVars(t.Elem, subst))
	case types.KindArray:
		return types.Array(substituteTypeVars(t.Elem, subst), t.ArrayLen)
	case types.KindMap:
		return types.Map(substituteTypeVars(t.Key, subst), substituteTypeVars(t.Val, subst))
	case types.KindSet:
		return types.Set(substituteTypeVars(t.Elem, subst))
	case types.KindOptional:
		return types.Optional(substituteTypeVars(t.Elem, subst))
	case types.KindPromise:
		return types.Promise(substituteTypeVars(t.Elem, subst))
	case types.KindFunc:
		var ps []*types.Type
		for _, p := range t.ParamTypes {
			ps = append(ps, substituteTypeVars(p, subst))
		}
		r := substituteTypeVars(t.Result, subst)
		return types.FuncType(ps, r)
	case types.KindTuple:
		var es []*types.Type
		for _, e := range t.TupleElems {
			es = append(es, substituteTypeVars(e, subst))
		}
		return types.Tuple(es)
	}
	if len(t.Args) == 0 {
		return t
	}
	na := make([]*types.Type, len(t.Args))
	for i, a := range t.Args {
		na[i] = substituteTypeVars(a, subst)
	}
	nt := *t
	nt.Args = na
	return &nt
}

func splitQualified(name string) []string {
	name = strings.ReplaceAll(name, "::", ".")
	parts := strings.Split(name, ".")
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *Checker) resolveModuleChain(mi *ModuleInfo, segs []string) (*ModuleInfo, bool) {
	if len(segs) == 0 || mi == nil {
		return nil, false
	}
	cur, ok := mi.Aliases[segs[0]]
	if !ok {
		cur, ok = c.findImportedModule(mi, segs[0])
	}
	if !ok {
		return nil, false
	}
	for _, s := range segs[1:] {
		sym, ok := cur.Exports[s]
		if !ok || sym.Kind != SymModule {
			return nil, false
		}
		cur = sym.Mod
	}
	return cur, true
}

func (c *Checker) findImportedModule(mi *ModuleInfo, name string) (*ModuleInfo, bool) {
	if name == "" {
		return nil, false
	}
	for _, imp := range mi.File.Imports {
		if imp.Selective {
			continue
		}
		alias := imp.Alias
		if alias == "" {
			alias = importBaseName(imp.Path)
		}
		if alias == name {
			if lm := c.importTarget(mi, imp); lm != nil {
				return c.modOf(lm), true
			}
		}
	}
	return nil, false
}

func (c *Checker) importTarget(mi *ModuleInfo, imp *ast.ImportDecl) *loader.Module {
	for _, b := range mi.LM.ImportMap {
		if b.Decl == imp {
			return b.Target
		}
	}
	return nil
}

func importBaseName(p string) string {
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "../")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if strings.HasPrefix(p, "std.") {
		return strings.TrimPrefix(p, "std.")
	}
	if strings.HasPrefix(p, "internal.") {
		return strings.TrimPrefix(p, "internal.")
	}
	return p
}

// ---------------------------------------------------------------------------
// Phase C: imports / exports
// ---------------------------------------------------------------------------

func (c *Checker) resolveImports(mi *ModuleInfo) {
	c.mod = mi
	for _, imp := range mi.File.Imports {
		lm := c.importTarget(mi, imp)
		if lm == nil {
			continue
		}
		md := c.modOf(lm)
		if md == nil {
			continue
		}
		if imp.Selective {
			for _, it := range imp.Items {
				sym, ok := md.Exports[it.Name]
				if !ok {
					c.Diag.Errorf(mi.Path, it.Span.Start.Line, it.Span.Start.Col, "module %q does not export %q", imp.Path, it.Name)
					continue
				}
				local := it.Name
				if it.Alias != "" {
					local = it.Alias
				}
				mi.Selects[local] = sym
			}
			continue
		}
		if imp.Alias != "" {
			mi.Aliases[imp.Alias] = md
		}
		base := importBaseName(imp.Path)
		if base != "" {
			if _, exists := mi.Aliases[base]; !exists {
				mi.Aliases[base] = md
			}
		}
		if imp.Alias == "" {
			for name, sym := range md.Exports {
				if _, exists := mi.Selects[name]; !exists {
					mi.Selects[name] = sym
				}
			}
		}
	}
	for _, ex := range mi.File.Exports {
		for _, it := range ex.Items {
			sym := c.lookupTopLevel(mi, it.Name)
			if sym == nil {
				c.Diag.Errorf(mi.Path, it.Span.Start.Line, it.Span.Start.Col, "cannot export unknown symbol %q", it.Name)
				continue
			}
			name := it.Name
			if it.Alias != "" {
				name = it.Alias
			}
			mi.Exports[name] = sym
		}
	}
}

// ---------------------------------------------------------------------------
// Phase D: layouts
// ---------------------------------------------------------------------------

func (c *Checker) settleLayouts() {
	for _, td := range c.Info.Classes {
		if td.Class == nil || len(td.TypeParams) > 0 {
			td.AllFields = append(td.AllFields, td.OwnFields...)
			continue
		}
		if td.Class.BaseClass != nil {
			base := c.resolveTypeDefByRef(td.Mod, td.Class.BaseClass)
			if base == nil {
				c.Diag.Errorf(td.Mod.Path, td.Class.BaseClass.Span().Start.Line, td.Class.BaseClass.Span().Start.Col, "unknown base type %q", td.Class.BaseClass.Name)
			} else if base.Kind == "interface" || base.Sem == types.Error {
				c.Diag.Errorf(td.Mod.Path, td.Class.BaseClass.Span().Start.Line, td.Class.BaseClass.Span().Start.Col, "interface %q must be listed after impl:", td.Class.BaseClass.Name)
			} else if base.Kind != "class" {
				c.Diag.Errorf(td.Mod.Path, td.Class.BaseClass.Span().Start.Line, td.Class.BaseClass.Span().Start.Col, "base type %q must be a class or interface", td.Class.BaseClass.Name)
			} else {
				if base.Final {
					c.Diag.Errorf(td.Mod.Path, td.Class.Span().Start.Line, td.Class.Span().Start.Col, "cannot inherit from final class %q", base.Name)
				}
				td.Base = base
			}
		}
		for _, ir := range td.Class.Interfaces {
			it := c.resolveTypeDefByRef(td.Mod, ir)
			if it == nil {
				c.Diag.Errorf(td.Mod.Path, ir.Span().Start.Line, ir.Span().Start.Col, "unknown interface %q", ir.Name)
				continue
			}
			if it.Kind != "interface" && !(it.Sem != nil && it.Sem.IsError) {
				c.Diag.Errorf(td.Mod.Path, ir.Span().Start.Line, ir.Span().Start.Col, "%q is not an interface", ir.Name)
				continue
			}
			td.Interfaces = append(td.Interfaces, it)
		}
	}
	color := map[*TypeDef]int{}
	var order []*TypeDef
	var visit func(t *TypeDef) bool
	visit = func(t *TypeDef) bool {
		switch color[t] {
		case 1:
			return false
		case 2:
			return true
		}
		color[t] = 1
		if t.Base != nil && !visit(t.Base) {
			return false
		}
		color[t] = 2
		order = append(order, t)
		return true
	}
	for _, td := range c.Info.Classes {
		if td.Kind == "enum" || td.Kind == "interface" {
			continue
		}
		if color[td] == 0 {
			if !visit(td) {
				c.Diag.Errorf(td.Mod.Path, td.Class.Span().Start.Line, td.Class.Span().Start.Col, "cyclic inheritance involving %q", td.Name)
				color[td] = 2
			}
		}
	}
	for _, td := range order {
		if td.Kind == "enum" || td.Kind == "interface" {
			continue
		}
		td.AllFields = td.AllFields[:0]
		if td.Base != nil {
			td.AllFields = append(td.AllFields, td.Base.AllFields...)
		}
		idx := len(td.AllFields)
		seen := map[string]bool{}
		for _, f := range td.AllFields {
			seen[f.Name] = true
		}
		for _, f := range td.OwnFields {
			if f.Static {
				continue
			}
			if seen[f.Name] {
				c.Diag.Errorf(td.Mod.Path, td.Class.Span().Start.Line, td.Class.Span().Start.Col, "duplicate field %q in %q", f.Name, td.Name)
			}
			seen[f.Name] = true
			f.Index = idx
			idx++
			td.AllFields = append(td.AllFields, f)
		}
		var all []*FuncInfo
		pos := map[int64]int{}
		add := func(m *FuncInfo) {
			if m == nil || m.IsCtor || m.IsDtor || m.IsStatic || m.Operator != "" {
				return
			}
			if p, ok := pos[m.MethodID]; ok {
				all[p] = m
			} else {
				pos[m.MethodID] = len(all)
				all = append(all, m)
			}
		}
		if td.Base != nil {
			for _, m := range td.Base.AllMethods {
				add(m)
			}
		}
		for _, m := range td.OwnMethods {
			add(m)
		}
		td.AllMethods = all
	}
	for _, td := range c.Info.Classes {
		if (td.Kind != "class" && td.Kind != "struct") || td.Class == nil || len(td.TypeParams) > 0 {
			continue
		}
		if td.Base != nil {
			for _, it := range td.Base.Interfaces {
				found := false
				for _, x := range td.Interfaces {
					if x == it {
						found = true
					}
				}
				if !found {
					td.Interfaces = append(td.Interfaces, it)
				}
			}
		}
		if td.Kind != "class" {
			continue
		}
		for _, it := range td.Interfaces {
			for _, im := range it.OwnMethods {
				got := c.findMatchingMethod(td, im)
				if got == nil {
					if c.findMethodInType(td, im.Name) {
						c.Diag.Errorf(td.Mod.Path, td.Class.Span().Start.Line, td.Class.Span().Start.Col, "class %q method %q does not match interface %q signature", td.Name, im.Name, it.Name)
					} else {
						c.Diag.Errorf(td.Mod.Path, td.Class.Span().Start.Line, td.Class.Span().Start.Col, "class %q does not implement method %q of interface %q", td.Name, im.Name, it.Name)
					}
				}
			}
		}
	}
}

func typeMethods(td *TypeDef) []*FuncInfo {
	if td == nil {
		return nil
	}
	if len(td.AllMethods) > 0 {
		return td.AllMethods
	}
	return td.OwnMethods
}

func (c *Checker) findMethodInType(td *TypeDef, name string) bool {
	for _, m := range typeMethods(td) {
		if m.Name == name {
			return true
		}
	}
	return false
}

func methodSigMatch(got, want *FuncInfo) bool {
	if got == nil || want == nil {
		return false
	}
	if got.Decl != nil && want.Decl != nil && got.Decl.ConstMethod != want.Decl.ConstMethod {
		return false
	}
	if !types.Equal(got.Result, want.Result) {
		return false
	}
	if len(got.Params) != len(want.Params) {
		return false
	}
	for i := range want.Params {
		if !types.Equal(got.Params[i].Type, want.Params[i].Type) {
			return false
		}
	}
	return true
}

func (c *Checker) findMatchingMethod(td *TypeDef, want *FuncInfo) *FuncInfo {
	if td == nil || want == nil {
		return nil
	}
	for _, m := range typeMethods(td) {
		if m.Name == want.Name && methodSigMatch(m, want) {
			return m
		}
	}
	return nil
}

func (c *Checker) typeHasInterface(td *TypeDef, want *TypeDef) bool {
	if td == nil || want == nil {
		return false
	}
	for _, it := range td.Interfaces {
		if it == want {
			return true
		}
		if want.Sem != nil && want.Sem.IsError && it.Sem != nil && it.Sem.IsError {
			return true
		}
	}
	return false
}

func (c *Checker) resolveTypeDefByRef(mi *ModuleInfo, ref *ast.TypeRef) *TypeDef {
	if ref == nil {
		return nil
	}
	return c.lookupTypeDef(mi, ref.Name)
}

// ---------------------------------------------------------------------------
// Phase E: body checking
// ---------------------------------------------------------------------------

func (c *Checker) checkModule(mi *ModuleInfo) {
	c.mod = mi
	c.file = mi.File
	for _, g := range mi.GlobalOrd {
		c.checkGlobal(g)
	}
	for _, td := range c.Info.Classes {
		if td.Mod != mi || td.Class == nil {
			continue
		}
		c.checkClassBodies(td)
	}
	for _, fn := range c.Info.AllFuncs {
		if fn.Mod != mi || fn.Receiver != nil || fn.IsExtern {
			continue
		}
		c.checkFuncBody(fn)
	}
}

func (c *Checker) checkModuleBodies(mi *ModuleInfo) {
	// A second pass is currently a no-op because checking happens after
	// imports are resolved; kept as a hook for future cross-module refinements.
}

func (c *Checker) checkGlobal(vi *VarInfo) {
	d := vi.Decl
	if d == nil {
		return
	}
	if d.Init == nil {
		if vi.Type == nil {
			vi.Type = types.Unknown
		}
		return
	}
	c.pushBlock(true)
	initT := c.checkValue(d.Init, vi.Type)
	c.popBlock()
	if vi.Type == nil {
		vi.Type = initT
	} else if vi.Type.Kind != types.KindUnknown {
		c.assignCheck(d.Init, vi.Type, "variable "+d.Name)
	}
	if vi.Type == nil {
		vi.Type = types.Unknown
	}
}

func (c *Checker) checkClassBodies(td *TypeDef) {
	prevType := c.curType
	prevSubst := c.genericSubst
	c.curType = td
	if len(td.TypeParams) > 0 {
		c.genericSubst = map[string]*types.Type{}
	} else {
		c.genericSubst = nil
	}
	for _, fi := range td.OwnFields {
		d := fi.Decl
		if d == nil || d.Init == nil {
			continue
		}
		c.pushBlock(true)
		initT := c.checkValue(d.Init, fi.Type)
		c.popBlock()
		if fi.Type == nil {
			fi.Type = initT
		} else if fi.Type.Kind != types.KindUnknown {
			c.assignCheck(d.Init, fi.Type, "field "+d.Name)
		}
	}
	for _, d := range td.Class.StaticFields {
		vi := c.Info.StaticVars[d]
		if vi == nil {
			continue
		}
		if d.Init != nil {
			c.pushBlock(true)
			initT := c.checkValue(d.Init, vi.Type)
			c.popBlock()
			if vi.Type == nil {
				vi.Type = initT
			} else if vi.Type.Kind != types.KindUnknown {
				c.assignCheck(d.Init, vi.Type, "static field "+d.Name)
			}
		}
		if vi.Type == nil {
			vi.Type = types.Unknown
		}
	}
	var fns []*FuncInfo
	fns = append(fns, td.OwnMethods...)
	fns = append(fns, td.Ctors...)
	if td.Dtor != nil {
		fns = append(fns, td.Dtor)
	}
	for _, fn := range fns {
		c.checkFuncBody(fn)
	}
	if td.Class != nil && len(td.Class.Inits) > 0 {
		for _, ib := range td.Class.Inits {
			if ib == nil || ib.Body == nil {
				continue
			}
			c.pushBlock(true)
			if td.Sem != nil {
				vi := c.declareLocal("this", td.Sem, nil, false)
				if vi != nil {
					vi.IsThis = true
				}
				c.thisVar = vi
			}
			c.inInit = true
			for _, st := range ib.Body.Stmts {
				c.checkStmt(st)
			}
			c.thisVar = nil
			c.inInit = false
			c.popBlock()
		}
	}
	c.curType = prevType
	c.genericSubst = prevSubst
}

// ---------------------------------------------------------------------------
// Scopes, declarations, diagnostics
// ---------------------------------------------------------------------------

func (c *Checker) pushBlock(isFunc bool) {
	c.curBlock = &BlockScope{Parent: c.curBlock, Vars: map[string]*VarInfo{}, IsFunc: isFunc}
}

func (c *Checker) popBlock() {
	if c.curBlock != nil {
		c.curBlock = c.curBlock.Parent
	}
}

func (c *Checker) declareLocal(name string, t *types.Type, decl *ast.VarDecl, constVal bool) *VarInfo {
	if t == nil {
		t = types.Unknown
	}
	vi := &VarInfo{Name: name, Type: t, Decl: decl, Const: constVal}
	if c.curBlock != nil {
		if _, exists := c.curBlock.Vars[name]; exists {
			line, col := 0, 0
			if decl != nil {
				line, col = decl.Span().Start.Line, decl.Span().Start.Col
			}
			c.Diag.Errorf(c.filePath(), line, col, "redeclaration of %q in the same scope", name)
		}
		c.curBlock.Vars[name] = vi
	}
	if decl != nil {
		c.Info.Vars[decl] = vi
	}
	return vi
}

func (c *Checker) lookupLocal(name string) *VarInfo {
	if c.curBlock == nil {
		return nil
	}
	return c.curBlock.lookup(name)
}

func (c *Checker) diagAt(n ast.Node, format string, args ...any) {
	if n == nil {
		c.Diag.Errorf(c.filePath(), 0, 0, format, args...)
		return
	}
	p := n.Span().Start
	c.Diag.Errorf(c.filePathOf(p), p.Line, p.Col, format, args...)
}

func (c *Checker) warnAt(n ast.Node, format string, args ...any) {
	if n == nil {
		c.Diag.Warn(c.filePath(), 0, 0, fmt.Sprintf(format, args...))
		return
	}
	p := n.Span().Start
	c.Diag.Warn(c.filePathOf(p), p.Line, p.Col, fmt.Sprintf(format, args...))
}

func (c *Checker) filePath() string {
	if c.mod != nil && c.mod.Path != "" {
		return c.mod.Path
	}
	if c.file != nil {
		return c.file.Path
	}
	return ""
}

func (c *Checker) filePathOf(p ast.Pos) string {
	if p.File != "" {
		return p.File
	}
	return c.filePath()
}

func (c *Checker) modOf(lm *loader.Module) *ModuleInfo {
	if lm == nil {
		return nil
	}
	if mi, ok := c.mods[lm]; ok {
		return mi
	}
	mi := &ModuleInfo{
		Name:    lm.Name,
		Path:    lm.Path,
		File:    lm.File,
		LM:      lm,
		Types:   map[string]*TypeDef{},
		Funcs:   map[string][]*FuncInfo{},
		Globals: map[string]*VarInfo{},
		Aliases: map[string]*ModuleInfo{},
		Selects: map[string]*Sym{},
		Exports: map[string]*Sym{},
	}
	c.mods[lm] = mi
	return mi
}

func (c *Checker) typeDefOf(t *types.Type) *TypeDef {
	if t == nil {
		return nil
	}
	if td, ok := t.DeclType.(*TypeDef); ok {
		return td
	}
	if t.IsError {
		return c.builtinTypes["error"]
	}
	return nil
}

func findField(td *TypeDef, name string) *FieldInfo {
	if td == nil {
		return nil
	}
	for _, f := range td.AllFields {
		if f.Name == name {
			return f
		}
	}
	for _, f := range td.OwnFields {
		if f.Name == name && !f.Static {
			return f
		}
	}
	return nil
}

func findStaticField(td *TypeDef, name string) *VarInfo {
	if td == nil {
		return nil
	}
	if v, ok := td.StaticFields[name]; ok {
		return v
	}
	for t := td.Base; t != nil; t = t.Base {
		if v, ok := t.StaticFields[name]; ok {
			return v
		}
	}
	return nil
}

func findEnumMember(td *TypeDef, name string) *EnumMember {
	if td == nil || td.EnumValues == nil {
		return nil
	}
	return td.EnumValues[name]
}

func (c *Checker) findMethodInHierarchy(td *TypeDef, name string, typeArgs []*types.Type) []*FuncInfo {
	if td == nil {
		return nil
	}
	for t := td; t != nil; t = t.Base {
		if ms := t.Methods[name]; len(ms) > 0 {
			return ms
		}
	}
	for _, it := range td.Interfaces {
		if ms := it.Methods[name]; len(ms) > 0 {
			return ms
		}
	}
	return nil
}

func methodTypes(fi *FuncInfo) []*types.Type {
	var out []*types.Type
	for _, p := range fi.Params {
		out = append(out, p.Type)
	}
	return out
}

// implements reports whether `got` satisfies interface `want`.
func (c *Checker) implements(got, want *types.Type) bool {
	if got == nil || want == nil {
		return true
	}
	if types.Equal(got, want) {
		return true
	}
	if want.Kind == types.KindInterface && want.IsError {
		if got.Kind == types.KindInterface && got.IsError {
			return true
		}
		td := c.typeDefOf(got)
		if td == nil || td.Kind != "class" {
			return false
		}
		errTD := c.builtinTypes["error"]
		if !c.typeHasInterface(td, errTD) {
			return false
		}
		if errTD == nil {
			return true
		}
		for _, im := range errTD.OwnMethods {
			if c.findMatchingMethod(td, im) == nil {
				return false
			}
		}
		return true
	}
	if want.Kind == types.KindInterface {
		wt := c.typeDefOf(want)
		if wt == nil {
			return false
		}
		if got.Kind == types.KindInterface {
			gt := c.typeDefOf(got)
			if gt == nil {
				return false
			}
			for _, im := range wt.OwnMethods {
				if c.findMatchingMethod(gt, im) == nil {
					return false
				}
			}
			return true
		}
		gt := c.typeDefOf(got)
		if gt == nil || gt.Kind != "class" {
			return false
		}
		if !c.typeHasInterface(gt, wt) {
			return false
		}
		for _, im := range wt.OwnMethods {
			if c.findMatchingMethod(gt, im) == nil {
				return false
			}
		}
		return true
	}
	return false
}

func (c *Checker) lookupPrelude(name string) *Sym {
	if c.mod == nil || c.mod.IsStdlib {
		return nil
	}
	if c.preludeMod == nil {
		if pm := c.L.PreludeModule(); pm != nil {
			c.preludeMod = c.modOf(pm)
		}
	}
	if c.preludeMod == nil || c.preludeMod == c.mod {
		return nil
	}
	if sym, ok := c.preludeMod.Exports[name]; ok {
		return sym
	}
	return nil
}

func (c *Checker) lookupTopLevel(mi *ModuleInfo, name string) *Sym {
	if mi == nil {
		return nil
	}
	if td, ok := mi.Types[name]; ok {
		return &Sym{Kind: SymType, Name: name, TypeDef: td, Type: td.Sem}
	}
	if fs := mi.Funcs[name]; len(fs) > 0 {
		return &Sym{Kind: SymFunc, Name: name, Func: fs[0], Funcs: fs}
	}
	if v, ok := mi.Globals[name]; ok {
		return &Sym{Kind: SymVar, Name: name, Var: v, Type: v.Type}
	}
	if sym, ok := mi.Selects[name]; ok {
		return sym
	}
	// Prelude names (print/println/eprintln from std.io) are visible in
	// non-stdlib modules without an explicit import.
	if !mi.IsStdlib && !mi.IsPrelude {
		if sym := c.lookupPrelude(name); sym != nil {
			return sym
		}
	}
	if mod, ok := mi.Aliases[name]; ok {
		return &Sym{Kind: SymModule, Name: name, Mod: mod}
	}
	if name == "error" {
		if td, ok := c.builtinTypes["error"]; ok {
			return &Sym{Kind: SymType, Name: name, TypeDef: td, Type: types.Error}
		}
	}
	if sym := c.builtinFuncSym(name); sym != nil {
		return sym
	}
	if sym := c.lookupPrelude(name); sym != nil {
		return sym
	}
	return nil
}

func (c *Checker) builtinFuncSym(name string) *Sym {
	switch name {
	case "string", "bool", "i8", "i16", "i32", "i64", "i128", "u8", "u16", "u32", "u64", "u128",
		"byte", "char", "f64", "decimal", "vector", "array", "map", "set", "optional", "Promise", "unknown":
		return &Sym{Kind: SymType, Name: name, Type: types.TypeValue(types.Builtin(name))}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Entry point validation
// ---------------------------------------------------------------------------

func (c *Checker) checkMain() {
	if c.Info.Entry == nil {
		return
	}
	var mains []*FuncInfo
	for _, fn := range c.Info.AllFuncs {
		if fn.Receiver == nil && fn.Name == "main" {
			mains = append(mains, fn)
		}
	}
	if len(mains) == 0 {
		c.Diag.Errorf(c.Info.Entry.Path, 1, 1, "no main function found in entry module %q", c.Info.Entry.Name)
		return
	}
	var valid []*FuncInfo
	for _, fn := range mains {
		if len(fn.Params) != 0 {
			continue
		}
		res := fn.Result
		if res != nil && res.Kind == types.KindPromise {
			res = res.Elem
		}
		if res == nil || res.Kind == types.KindVoid || (res.Kind == types.KindInt && types.Equal(res, types.I32)) {
			valid = append(valid, fn)
		}
	}
	if len(valid) == 0 {
		if d := mains[0].Decl; d != nil {
			c.Diag.Errorf(c.mainsPath(mains[0]), d.Span().Start.Line, d.Span().Start.Col, "main must have signature void main(), i32 main() or async variants")
		}
		return
	}
	if len(valid) > 1 {
		if d := valid[1].Decl; d != nil {
			c.Diag.Errorf(c.mainsPath(valid[1]), d.Span().Start.Line, d.Span().Start.Col, "multiple main functions defined across modules; select the entry module explicitly")
		}
	}
	c.Info.Entry.InitFunc = valid[0]
}

func (c *Checker) mainsPath(fn *FuncInfo) string {
	if fn.Mod != nil {
		return fn.Mod.Path
	}
	return ""
}

func cloneMap[K comparable, V any](in map[K]V) map[K]V {
	out := make(map[K]V, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *Checker) snapshotInfoMaps() *Info {
	in := c.Info
	return &Info{
		Types:          cloneMap(in.Types),
		Syms:           cloneMap(in.Syms),
		Idents:         cloneMap(in.Idents),
		Members:        cloneMap(in.Members),
		Calls:          cloneMap(in.Calls),
		Vars:           cloneMap(in.Vars),
		Destructs:      cloneMap(in.Destructs),
		RangeVars:      cloneMap(in.RangeVars),
		InitTypes:      cloneMap(in.InitTypes),
		InitStructs:    cloneMap(in.InitStructs),
		FuncRefs:       cloneMap(in.FuncRefs),
		SwitchCases:    cloneMap(in.SwitchCases),
		Lambdas:        cloneMap(in.Lambdas),
		BinOps:         cloneMap(in.BinOps),
		UnaryOps:       cloneMap(in.UnaryOps),
		CastTargets:    cloneMap(in.CastTargets),
		IsChecks:       cloneMap(in.IsChecks),
		AsChecks:       cloneMap(in.AsChecks),
		Coalesce:       cloneMap(in.Coalesce),
		OptionalChains: cloneMap(in.OptionalChains),
		NameOf:         cloneMap(in.NameOf),
		ReflectTypes:   cloneMap(in.ReflectTypes),
		CatchTypes:     cloneMap(in.CatchTypes),
		ParamVars:      cloneMap(in.ParamVars),
	}
}

func (c *Checker) restoreInfoMaps(s *Info) {
	if s == nil {
		return
	}
	c.Info.Types = s.Types
	c.Info.Syms = s.Syms
	c.Info.Idents = s.Idents
	c.Info.Members = s.Members
	c.Info.Calls = s.Calls
	c.Info.Vars = s.Vars
	c.Info.Destructs = s.Destructs
	c.Info.RangeVars = s.RangeVars
	c.Info.InitTypes = s.InitTypes
	c.Info.InitStructs = s.InitStructs
	c.Info.FuncRefs = s.FuncRefs
	c.Info.SwitchCases = s.SwitchCases
	c.Info.Lambdas = s.Lambdas
	c.Info.BinOps = s.BinOps
	c.Info.UnaryOps = s.UnaryOps
	c.Info.CastTargets = s.CastTargets
	c.Info.IsChecks = s.IsChecks
	c.Info.AsChecks = s.AsChecks
	c.Info.Coalesce = s.Coalesce
	c.Info.OptionalChains = s.OptionalChains
	c.Info.NameOf = s.NameOf
	c.Info.ReflectTypes = s.ReflectTypes
	c.Info.CatchTypes = s.CatchTypes
	c.Info.ParamVars = s.ParamVars
}

func instKey(fn *FuncInfo, args []*types.Type) string {
	var b strings.Builder
	if fn != nil {
		b.WriteString(fn.Name)
		b.WriteByte('@')
		if fn.Mod != nil {
			b.WriteString(fn.Mod.Path)
		}
	}
	for _, a := range args {
		b.WriteByte(':')
		if a != nil {
			b.WriteString(a.String())
		}
	}
	return b.String()
}

// recheckGenericInstantiations re-checks generic function bodies with concrete
// type arguments so operators and member uses are validated at the instantiation site.
func (c *Checker) recheckGenericInstantiations() {
	type inst struct {
		fn   *FuncInfo
		args []*types.Type
	}
	seen := map[string]bool{}
	var list []inst
	add := func(fn *FuncInfo, args []*types.Type) {
		if fn == nil || fn.Decl == nil || len(args) == 0 {
			return
		}
		origin := fn
		if fn.GenericOrigin != nil {
			origin = fn.GenericOrigin
		}
		tps := origin.Decl.TypeParams
		if len(tps) == 0 && origin.Receiver != nil {
			tps = origin.Receiver.TypeParams
		}
		if len(tps) == 0 {
			return
		}
		key := instKey(origin, args)
		if seen[key] {
			return
		}
		seen[key] = true
		list = append(list, inst{fn: origin, args: args})
	}
	for _, ci := range c.Info.Calls {
		if ci == nil {
			continue
		}
		if ci.Func != nil {
			add(ci.Func, ci.TypeArgs)
		}
		if ci.Method != nil {
			args := ci.TypeArgs
			if len(args) == 0 && ci.RecvType != nil {
				args = ci.RecvType.Args
			}
			add(ci.Method, args)
		}
	}
	if len(list) == 0 {
		return
	}
	snap := c.snapshotInfoMaps()
	savedChecked := c.checked
	c.checked = map[*FuncInfo]bool{}
	for _, it := range list {
		// Drop cached expression types so each instantiation substitutes its own type arguments.
		c.restoreInfoMaps(newInfo(c.Diag))
		fn := it.fn
		if fn.Decl == nil || fn.Decl.Body == nil {
			continue
		}
		savedTP := c.typeParams
		savedSubst := c.genericSubst
		savedMod := c.mod
		c.mod = fn.Mod
		if fn.Mod != nil {
			c.file = fn.Mod.File
		}
		c.typeParams = map[string]*types.Type{}
		c.genericSubst = map[string]*types.Type{}
		tps := fn.Decl.TypeParams
		if len(tps) == 0 && fn.Receiver != nil {
			tps = fn.Receiver.TypeParams
		}
		for i, tp := range tps {
			if i < len(it.args) {
				c.typeParams[tp.Name] = it.args[i]
				c.genericSubst[tp.Name] = it.args[i]
			}
		}
		c.checkFuncBodyInner(fn)
		c.typeParams = savedTP
		c.genericSubst = savedSubst
		c.mod = savedMod
	}
	c.checked = savedChecked
	c.restoreInfoMaps(snap)
}
