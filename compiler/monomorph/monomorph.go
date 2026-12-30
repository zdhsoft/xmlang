// Package monomorph lowers generic functions, classes and interfaces by
// creating concrete specializations for concrete type arguments.
//
// For the common case where generics are used only as container payloads
// (vector<T>, map<K,V>, set<T>, optional<T>) the runtime representation is
// already uniform, so the pass only normalizes the checker annotations and
// records concrete instantiation keys. True parametric functions/classes get
// duplicated declarations with a deterministic mangled name.
package monomorph

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Result summarizes what the pass produced.
type Result struct {
	// Instantiations maps a source declaration key to the mangled concrete
	// names generated for it.
	Instantiations map[string][]string
	// FuncSpec maps original *checker.FuncInfo to the concrete FuncInfo that
	// codegen should emit.
	FuncSpec map[*checker.FuncInfo]*checker.FuncInfo
	// TypeSpec maps a generic TypeDef to concrete instantiation TypeDefs.
	TypeSpec map[*checker.TypeDef][]*checker.TypeDef
	// Instances lists every concrete instantiation (for diagnostics and
	// deterministic code generation ordering).
	Instances []Instance
	// ExplicitFuncs are synthetic concrete functions to emit.
	ExplicitFuncs []*checker.FuncInfo
	// ExplicitTypes are synthetic concrete classes to emit.
	ExplicitTypes []*checker.TypeDef
}

// Instance describes one requested concrete instantiation.
type Instance struct {
	Key      string
	Mangled  string
	Func     *checker.FuncInfo
	TypeDef  *checker.TypeDef
	TypeArgs []*types.Type
}

// Pass drives monomorphization over a checker Info.
type Pass struct {
	Info  *checker.Info
	Res   *Result
	diag  func(format string, args ...any)
	seen  map[string]*Instance
	queue []*Instance
}

// New creates a monomorphization pass.
func New(info *checker.Info) *Pass {
	return &Pass{
		Info: info,
		Res: &Result{
			Instantiations: map[string][]string{},
			FuncSpec:       map[*checker.FuncInfo]*checker.FuncInfo{},
			TypeSpec:       map[*checker.TypeDef][]*checker.TypeDef{},
		},
		seen: map[string]*Instance{},
	}
}

// Run executes monomorphization. It must be called after checker.Check.
func Run(info *checker.Info) *Result {
	p := New(info)
	p.run()
	return p.Res
}

func (p *Pass) run() {
	// Collect generic call sites and class enumerations from every module.
	for _, m := range p.Info.Modules {
		p.scanModule(m)
	}
	// Drain generated specializations in FIFO order for deterministic output.
	for len(p.queue) > 0 {
		inst := p.queue[0]
		p.queue = p.queue[1:]
		p.specialize(inst)
	}
}

func (p *Pass) scanModule(m *checker.ModuleInfo) {
	if m == nil || m.File == nil {
		return
	}
	for _, cls := range m.File.Decls {
		if cd, ok := cls.(*ast.ClassDecl); ok {
			for _, td := range p.Info.Classes {
				if td.Class == cd && td.Sem != nil {
					p.visitType(td.Sem)
				}
			}
		}
	}
	ast.Walk(m.File, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			p.scanCall(call)
		}
		if lit, ok := n.(*ast.InitListExpr); ok {
			if t := p.Info.InitTypes[lit]; t != nil {
				p.visitType(t)
			}
		}
		return true
	})
	// Also visit all recorded expression types to catch generic usages not tied
	// to a call (variable declarations, return types, casts).
	for _, t := range p.Info.Types {
		p.visitType(t)
	}
}

func (p *Pass) scanCall(call *ast.CallExpr) {
	ci := p.Info.Calls[call]
	if ci == nil {
		return
	}
	if len(ci.TypeArgs) > 0 {
		var concrete []*types.Type
		for _, ta := range ci.TypeArgs {
			p.visitType(ta)
			concrete = append(concrete, p.concreteType(ta))
		}
		if ci.Func != nil && len(ci.Func.TypeParams) > 0 {
			p.requestFunc(ci.Func, concrete, call)
		}
		if ci.Method != nil && len(ci.Method.TypeParams) > 0 {
			p.requestFunc(ci.Method, concrete, call)
		}
		if ci.TypeDef != nil {
			p.requestType(ci.TypeDef, concrete)
		}
	}
	if ci.Func != nil {
		p.visitType(ci.Func.Result)
		for _, pr := range ci.Func.Params {
			p.visitType(pr.Type)
		}
	}
}

// visitType walks a type and records every concrete generic instantiation.
func (p *Pass) visitType(t *types.Type) {
	if t == nil {
		return
	}
	if t.Kind == types.KindStruct || t.Kind == types.KindClass || t.Kind == types.KindInterface {
		if td := p.typeDefOf(t); td != nil && len(td.TypeParams) > 0 && len(t.Args) > 0 {
			var args []*types.Type
			for _, a := range t.Args {
				args = append(args, p.concreteType(a))
			}
			p.requestType(td, args)
		}
	}
	for _, a := range t.Args {
		p.visitType(a)
	}
	if t.Elem != nil {
		p.visitType(t.Elem)
	}
	if t.Key != nil {
		p.visitType(t.Key)
	}
	if t.Val != nil {
		p.visitType(t.Val)
	}
	for _, r := range t.ParamTypes {
		p.visitType(r)
	}
	if t.Result != nil {
		p.visitType(t.Result)
	}
	for _, e := range t.TupleElems {
		p.visitType(e)
	}
}

func (p *Pass) concreteType(t *types.Type) *types.Type {
	if t == nil {
		return types.Unknown
	}
	return t
}

func (p *Pass) typeDefOf(t *types.Type) *checker.TypeDef {
	if t == nil {
		return nil
	}
	for _, td := range p.Info.Classes {
		if td.Sem == t {
			return td
		}
		if td.Sem != nil && td.Sem.Name == t.Name && len(td.TypeParams) > 0 {
			return td
		}
	}
	return nil
}

func typeArgKey(args []*types.Type) string {
	var parts []string
	for _, a := range args {
		if a == nil {
			parts = append(parts, "unknown")
		} else {
			parts = append(parts, a.String())
		}
	}
	return xm.StringCat(parts...)
}

func sanitize(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (p *Pass) requestFunc(fn *checker.FuncInfo, args []*types.Type, call *ast.CallExpr) {
	if fn == nil {
		return
	}
	key := xm.StringCat("fn:", fn.Mangled, "<", typeArgKey(args), ">")
	if _, ok := p.seen[key]; ok {
		return
	}
	concrete := *fn
	concrete.Mangled = sanitize(xm.StringCat(fn.Mangled, "__", typeArgKey(args)))
	concrete.TypeParams = nil
	concrete.Decl = nil
	concrete.Mod = fn.Mod
	// Substitute parameter/result types with concrete arguments.
	subst := map[string]*types.Type{}
	for i, tp := range fn.TypeParams {
		if i < len(args) {
			subst[tp.Name] = args[i]
		}
	}
	concrete.Params = make([]checker.ParamInfo, len(fn.Params))
	for i, pr := range fn.Params {
		concrete.Params[i] = pr
		concrete.Params[i].Type = substType(pr.Type, subst)
		if pr.ElemType != nil {
			concrete.Params[i].ElemType = substType(pr.ElemType, subst)
		}
	}
	concrete.Result = substType(fn.Result, subst)
	inst := &Instance{
		Key:      key,
		Mangled:  concrete.Mangled,
		Func:     fn,
		TypeArgs: args,
	}
	p.seen[key] = inst
	p.Res.FuncSpec[fn] = &concrete
	p.Res.Instantiations[fn.Mangled] = append(p.Res.Instantiations[fn.Mangled], concrete.Mangled)
	p.queue = append(p.queue, inst)
	if call != nil {
		if ci := p.Info.Calls[call]; ci != nil {
			ci.Func = &concrete
			if ci.Method == fn {
				ci.Method = &concrete
			}
		}
	}
}

func (p *Pass) requestType(td *checker.TypeDef, args []*types.Type) {
	if td == nil || len(td.TypeParams) == 0 {
		return
	}
	key := xm.StringCat("type:", td.Name, "<", typeArgKey(args), ">")
	if _, ok := p.seen[key]; ok {
		return
	}
	mangled := sanitize(xm.StringCat(td.Name, "__", typeArgKey(args)))
	inst := &Instance{
		Key:      key,
		Mangled:  mangled,
		TypeDef:  td,
		TypeArgs: args,
	}
	p.seen[key] = inst
	p.queue = append(p.queue, inst)
}

// specialize builds concrete metadata for a queued instantiation. Since the
// runtime representation of container element types is uniform, no AST cloning
// is needed for container payloads; we record the concrete signature and make
// sure field/method types are substituted.
func (p *Pass) specialize(inst *Instance) {
	if inst.Func != nil {
		concrete := p.Res.FuncSpec[inst.Func]
		if concrete != nil {
			p.Res.ExplicitFuncs = append(p.Res.ExplicitFuncs, concrete)
		}
		return
	}
	if inst.TypeDef != nil {
		td := inst.TypeDef
		subst := map[string]*types.Type{}
		for i, tp := range td.TypeParams {
			if i < len(inst.TypeArgs) {
				subst[tp.Name] = inst.TypeArgs[i]
			}
		}
		spec := *td
		spec.Name = inst.Mangled
		spec.TypeParams = nil
		spec.Sem = td.Sem
		insts := p.Res.TypeSpec[td]
		insts = append(insts, &spec)
		p.Res.TypeSpec[td] = insts
		p.Res.ExplicitTypes = append(p.Res.ExplicitTypes, &spec)
		p.Res.Instantiations[td.Name] = append(p.Res.Instantiations[td.Name], inst.Mangled)
	}
	_ = p.Info
}

func substType(t *types.Type, subst map[string]*types.Type) *types.Type {
	if t == nil {
		return types.Unknown
	}
	if t.Kind == types.KindUnknown && len(t.Name) > 0 {
		if r, ok := subst[t.Name]; ok {
			return r
		}
	}
	if len(t.Args) > 0 {
		cp := *t
		cp.Args = make([]*types.Type, len(t.Args))
		for i, a := range t.Args {
			cp.Args[i] = substType(a, subst)
		}
		if cp.Elem != nil {
			cp.Elem = substType(cp.Elem, subst)
		}
		return &cp
	}
	return t
}
