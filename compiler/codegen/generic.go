package codegen

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/checker"
	"github.com/xmcpp/xmcpp/compiler/types"
	"github.com/zdhsoft/xmutilsgo/xm"
)

func (g *gen) collectTypeSpecs() {
	if g.typeSpecs == nil {
		g.typeSpecs = map[string]*checker.TypeDef{}
	}
	consider := func(t *types.Type) {
		if t == nil {
			return
		}
		td := typeDefOfType(t)
		if td != nil && len(td.TypeParams) > 0 && len(t.Args) > 0 {
			g.specType(td, t.Args)
		}
	}
	for _, t := range g.info.Types {
		consider(t)
	}
	for _, ci := range g.info.Calls {
		if ci == nil {
			continue
		}
		consider(ci.Type)
		consider(ci.RecvType)
		if ci.TypeDef != nil && len(ci.TypeDef.TypeParams) > 0 && len(ci.TypeArgs) > 0 {
			g.specType(ci.TypeDef, ci.TypeArgs)
		}
	}
	for _, fn := range g.info.AllFuncs {
		if fn == nil {
			continue
		}
		if fn.Receiver != nil && len(fn.Receiver.TypeParams) > 0 && len(fn.TypeArgs) > 0 {
			g.specType(fn.Receiver, fn.TypeArgs)
		}
	}
}

func typeSpecKey(td *checker.TypeDef, args []*types.Type) string {
	id := int64(0)
	if td != nil {
		id = td.TypeID
	}
	return xm.StringCat(xm.I(id), ":", typeKey(args))
}

func (g *gen) specType(td *checker.TypeDef, args []*types.Type) *checker.TypeDef {
	if td == nil || len(td.TypeParams) == 0 || len(args) == 0 {
		return td
	}
	if g.typeSpecs == nil {
		g.typeSpecs = map[string]*checker.TypeDef{}
	}
	key := typeSpecKey(td, args)
	if sp, ok := g.typeSpecs[key]; ok {
		return sp
	}
	subst := map[string]*types.Type{}
	for i, tp := range td.TypeParams {
		if i < len(args) {
			subst[tp.Name] = args[i]
		}
	}
	sp := *td
	sp.TypeParams = nil
	sp.Name = sanitizeIdent(xm.StringCat(td.Name, "_", typeKey(args)))
	next := g.info.TypeIDNext
	if next < 200 {
		next = 200
		for _, ctd := range g.info.Classes {
			if ctd != nil && ctd.TypeID >= next {
				next = ctd.TypeID + 1
			}
		}
	}
	sp.TypeID = next
	g.info.TypeIDNext = next + 1
	sp.Sem = &types.Type{Kind: td.Sem.Kind, Name: td.Name, Args: args, Decl: td.Class, DeclType: &sp, GenericOf: td.Name}
	cloneFields := func(in []*checker.FieldInfo) []*checker.FieldInfo {
		out := make([]*checker.FieldInfo, 0, len(in))
		for _, f := range in {
			if f == nil {
				continue
			}
			nf := *f
			nf.Type = substTypeVar(f.Type, subst)
			nf.Owner = &sp
			out = append(out, &nf)
		}
		return out
	}
	sp.OwnFields = cloneFields(td.OwnFields)
	sp.AllFields = cloneFields(td.AllFields)
	g.typeSpecs[key] = &sp
	return &sp
}

func (g *gen) instantiatedTD(td *checker.TypeDef, t *types.Type) *checker.TypeDef {
	if td == nil {
		td = typeDefOfType(t)
	}
	if td != nil && len(td.TypeParams) > 0 {
		args := []*types.Type{}
		if t != nil {
			args = t.Args
		}
		if len(args) == 0 && g.curSubst != nil {
			for _, tp := range td.TypeParams {
				if at, ok := g.curSubst[tp.Name]; ok {
					args = append(args, at)
				}
			}
		}
		if len(args) > 0 {
			return g.specType(td, args)
		}
	}
	return td
}

func (g *gen) typeDefOfInst(t *types.Type) *checker.TypeDef {
	return g.instantiatedTD(typeDefOfType(t), t)
}

func (g *gen) emitSpecializedStructDecls() {
	var b strings.Builder
	for _, td := range g.typeSpecs {
		if td == nil || td.Kind == "interface" || td.Kind == "enum" || td.Class == nil {
			continue
		}
		fields := []string{"i64", "ptr"}
		for _, f := range td.AllFields {
			fields = append(fields, g.llFieldType(f.Type))
		}
		b.WriteString(xm.StringCat("%struct.", g.sanitize(td.Name), "_", xm.I(td.TypeID), " = type { ", strings.Join(fields, ", "), " }\n"))
	}
	if b.Len() > 0 {
		g.extraGlobals = append(g.extraGlobals, b.String())
	}
}

func (g *gen) emitSpecializedTypeDescriptors() {
	var b strings.Builder
	for _, td := range g.typeSpecs {
		if td == nil {
			continue
		}
		tid := td.TypeID
		name := td.Name
		kind := int64(1)
		if td.Kind == "struct" {
			kind = 2
		}
		parent := int64(-1)
		tnameSym := xm.StringCat(".tname_", g.sanitize(td.Name), "_", xm.I(td.TypeID))
		bytes := llEscapeBytes(name) + "\\00"
		b.WriteString(xm.StringCat("@", tnameSym, " = private unnamed_addr constant [", xm.I(len(name)+1), " x i8] c\"", bytes, "\", align 1\n"))
		tiSym := g.typeInfoSym(td)
		b.WriteString(xm.StringCat(
			"@", tiSym, " = internal global %struct.XmTypeInfo { ptr @", tnameSym,
			", i64 ", xm.I(tid),
			", i64 ", xm.I(kind),
			", i64 ", xm.I(parent),
			", ptr null, i64 0, ptr null, ptr null, i64 0 }, align 8\n"))
	}
	if b.Len() > 0 {
		g.extraGlobals = append(g.extraGlobals, b.String())
	}
}
