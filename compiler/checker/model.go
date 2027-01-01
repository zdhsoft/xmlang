// Package checker implements semantic analysis for xmcpp: symbol
// resolution, type checking, access control validation and annotation of the
// AST for later phases (monomorphization and IR generation).
package checker

import (
	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/loader"
	"github.com/xmcpp/xmcpp/compiler/types"
)

// SymKind classifies a resolved identifier/member.
type SymKind int

const (
	SymVar SymKind = iota
	SymField
	SymFunc
	SymMethod
	SymType
	SymModule
	SymEnumMember
	SymBuiltin
	SymSuper
	SymSpecial
)

// Sym is the result of resolving a name.
type Sym struct {
	Kind    SymKind
	Name    string
	Var     *VarInfo
	Field   *FieldInfo
	Func    *FuncInfo
	Funcs   []*FuncInfo
	Method  *FuncInfo
	Methods []*FuncInfo
	TypeDef *TypeDef
	Mod     *ModuleInfo
	EnumMem *EnumMember
	EnumVal int64
	Type    *types.Type
	// ImplicitThis marks a class member accessed without `this.`.
	ImplicitThis bool
	// OptionalUnwrap marks a member access on optional<T>.
	OptionalUnwrap bool
	// Static marks a static field or method accessed through a type.
	Static bool
	// Special values for compile-time special identifiers.
	SpecialKind  string
	SpecialText  string
	SpecialInt   int64
}

// VarInfo describes a variable (local, parameter or global).
type VarInfo struct {
	Name         string
	Type         *types.Type
	Decl         *ast.VarDecl
	Init         ast.Expr // initializer for static class fields (no VarDecl)
	Const        bool
	Global       bool
	Param        bool
	Field        *FieldInfo
	IsThis       bool
	Mod          *ModuleInfo
	Static       bool
	Func         *FuncInfo
	Index        int64
	ImplicitThis bool
	Access       string
	Owner        *TypeDef
}

// ParamInfo describes a function parameter.
type ParamInfo struct {
	Name     string
	Type     *types.Type
	Variadic bool
	ElemType *types.Type
}

// FieldInfo describes a struct/class field.
type FieldInfo struct {
	Name       string
	Type       *types.Type
	Access     string
	Decl       *ast.FieldDecl
	Owner      *TypeDef
	Index      int
	Static     bool
	Tags       map[string]string
	Decorators []ast.Decorator
}

// FuncInfo describes a free function, method or constructor.
type FuncInfo struct {
	Name       string
	Decl       *ast.FuncDecl
	Mod        *ModuleInfo
	Receiver   *TypeDef
	Params     []ParamInfo
	Result     *types.Type
	Variadic   bool
	IsCtor     bool
	IsDtor     bool
	IsStatic   bool
	IsAsync    bool
	IsExtern   bool
	IsForward  bool
	Export     bool
	Access     string
	MethodID   int64
	Operator   string
	Builtin    string
	Mangled    string
	TypeParams []ast.TypeParam
	// TypeArgs carries the concrete type arguments for a substituted generic
	// specialization (method or constructor). GenericOrigin points to the
	// unspecialized declaration when this FuncInfo is a substituted copy.
	TypeArgs      []*types.Type
	GenericOrigin *FuncInfo
}

// CtorInit records one resolved constructor initializer entry.
type CtorInit struct {
	Name  string
	Field *FieldInfo
	Base  *FuncInfo
	Args  []ast.Expr
}

// EnumMember is one enum constant.
type EnumMember struct {
	Name  string
	Value int64
	Index int
	Owner *TypeDef
}

// TypeDef describes a class, struct, interface or enum declaration.
type TypeDef struct {
	Kind         string // class | struct | interface | enum | alias
	Name         string
	Mod          *ModuleInfo
	Class        *ast.ClassDecl
	Enum         *ast.EnumDecl
	Sem          *types.Type
	TypeID       int64
	TypeParams   []ast.TypeParam
	Where        map[string][]string
	Base         *TypeDef
	Interfaces   []*TypeDef
	OwnFields    []*FieldInfo
	AllFields    []*FieldInfo
	StaticFields map[string]*VarInfo
	StaticOrd    []*VarInfo
	Methods      map[string][]*FuncInfo
	OwnMethods   []*FuncInfo
	AllMethods   []*FuncInfo
	Ctors        []*FuncInfo
	Dtor         *FuncInfo
	Members      []*EnumMember
	EnumValues   map[string]*EnumMember
	Underlying   *types.Type
	Export       bool
	Final        bool
	ImplicitCtor bool
	AliasTarget  *types.Type
}

// LambdaInfo records a lambda's resolved signature.
type LambdaInfo struct {
	Params   []ParamInfo
	Result   *types.Type
	Async    bool
	Func     *FuncInfo
	Captures []CaptureInfo
}

// CaptureInfo describes one captured variable in a closure.
type CaptureInfo struct {
	Name  string
	Var   *VarInfo
	ByRef bool
	This  bool
	Type  *types.Type
}

// ModuleInfo is the semantic view of one loaded module.
type ModuleInfo struct {
	Name        string
	Path        string
	File        *ast.File
	LM          *loader.Module
	IsStdlib    bool
	IsEntry     bool
	IsPrelude   bool
	Types       map[string]*TypeDef
	Funcs       map[string][]*FuncInfo
	Globals     map[string]*VarInfo
	GlobalOrd   []*VarInfo
	Aliases     map[string]*ModuleInfo
	Selects     map[string]*Sym
	Exports     map[string]*Sym
	Order       int
	InitFunc    *FuncInfo
	GlobalInits []*VarInfo
}

// CallKind describes a resolved call.
type CallKind int

const (
	CallFree CallKind = iota
	CallMethod
	CallCtor
	CallBuiltin
	CallConvert
	CallFuncValue
	CallStatic
	CallUnknown
)

// CallInfo describes a resolved call expression.
type CallInfo struct {
	Kind          CallKind
	Func          *FuncInfo
	Method        *FuncInfo
	TypeDef       *TypeDef
	Builtin       string
	Target        *types.Type
	RecvType      *types.Type
	RecvExpr      ast.Expr
	Variadic      bool
	SpreadArg     int
	Args          []*types.Type
	TypeArgs      []*types.Type
	FuncType      *types.Type
	IsCtor        bool
	IsConversion  bool
	IsStructLit   bool
	IsFuncRef     bool
	IsCheck       bool
	IsAs          bool
	IsSuper       bool
	OptionalChain bool
	Fields        []*FieldInfo
	Type          *types.Type
}

// FuncRefInfo records the target of a function reference expression.
type FuncRefInfo struct {
	Func    *FuncInfo
	Member  bool
	Recv    ast.Expr
	RecvTyp *types.Type
	Type    *types.Type
}

// RangeInfo describes a checked range-for statement.
type RangeInfo struct {
	Elem     *types.Type
	Kind     string // vector | array | set | map | string | range | enum | optional
	KeyType  *types.Type
	ValType  *types.Type
	Enum     *TypeDef
	DeclVar  *VarInfo
	Names    []*VarInfo
	Iterable *types.Type
}

// SwitchCaseInfo records constant values evaluated for a switch case.
type SwitchCaseInfo struct {
	Values  []int64
	StrVals []string
	IsStr   bool
}

// Info is the semantic annotation table shared with codegen.
type Info struct {
	Types          map[ast.Expr]*types.Type
	Syms           map[ast.Expr]*Sym
	Idents         map[*ast.Ident]*Sym
	Members        map[*ast.MemberExpr]*Sym
	Calls          map[*ast.CallExpr]*CallInfo
	Vars           map[*ast.VarDecl]*VarInfo
	Fields         map[*ast.FieldDecl]*FieldInfo
	StaticVars     map[*ast.FieldDecl]*VarInfo
	Funcs          map[*ast.FuncDecl]*FuncInfo
	ParamVars      map[*ast.Param]*VarInfo
	Destructs      map[*ast.DestructureStmt][]*VarInfo
	RangeVars      map[*ast.RangeForStmt]*RangeInfo
	InitTypes      map[*ast.InitListExpr]*types.Type
	InitStructs    map[*ast.InitListExpr]*TypeDef
	CtorInits      map[*ast.FuncDecl][]CtorInit
	FuncRefs       map[*ast.UnaryExpr]*FuncRefInfo
	SwitchCases    map[*ast.SwitchStmt][]SwitchCaseInfo
	TypeAliases    map[*ast.TypeAliasDecl]*types.Type
	Lambdas        map[*ast.LambdaExpr]*LambdaInfo
	BinOps         map[*ast.BinaryExpr]*FuncInfo
	UnaryOps       map[*ast.UnaryExpr]*FuncInfo
	CastTargets    map[ast.Expr]*types.Type
	IsChecks       map[*ast.CallExpr]*types.Type
	AsChecks       map[*ast.CallExpr]*types.Type
	Coalesce       map[*ast.BinaryExpr]*types.Type
	OptionalChains map[*ast.MemberExpr]bool
	NameOf         map[*ast.NameOfExpr]string
	ReflectTypes   map[*ast.ReflectExpr]*types.Type
	CatchTypes     map[*ast.CatchClause]*types.Type

	Modules    []*ModuleInfo
	Entry      *ModuleInfo
	Classes    []*TypeDef
	AllFuncs   []*FuncInfo
	Diag       *diag.List
	TypeIDNext int64
	Features   map[string]bool
}

func newInfo(list *diag.List) *Info {
	return &Info{
		Types:          map[ast.Expr]*types.Type{},
		Syms:           map[ast.Expr]*Sym{},
		Idents:         map[*ast.Ident]*Sym{},
		Members:        map[*ast.MemberExpr]*Sym{},
		Calls:          map[*ast.CallExpr]*CallInfo{},
		Vars:           map[*ast.VarDecl]*VarInfo{},
		Fields:         map[*ast.FieldDecl]*FieldInfo{},
		StaticVars:     map[*ast.FieldDecl]*VarInfo{},
		Funcs:          map[*ast.FuncDecl]*FuncInfo{},
		ParamVars:      map[*ast.Param]*VarInfo{},
		Destructs:      map[*ast.DestructureStmt][]*VarInfo{},
		RangeVars:      map[*ast.RangeForStmt]*RangeInfo{},
		InitTypes:      map[*ast.InitListExpr]*types.Type{},
		InitStructs:    map[*ast.InitListExpr]*TypeDef{},
		CtorInits:      map[*ast.FuncDecl][]CtorInit{},
		FuncRefs:       map[*ast.UnaryExpr]*FuncRefInfo{},
		SwitchCases:    map[*ast.SwitchStmt][]SwitchCaseInfo{},
		TypeAliases:    map[*ast.TypeAliasDecl]*types.Type{},
		Lambdas:        map[*ast.LambdaExpr]*LambdaInfo{},
		BinOps:         map[*ast.BinaryExpr]*FuncInfo{},
		UnaryOps:       map[*ast.UnaryExpr]*FuncInfo{},
		CastTargets:    map[ast.Expr]*types.Type{},
		IsChecks:       map[*ast.CallExpr]*types.Type{},
		AsChecks:       map[*ast.CallExpr]*types.Type{},
		Coalesce:       map[*ast.BinaryExpr]*types.Type{},
		OptionalChains: map[*ast.MemberExpr]bool{},
		NameOf:         map[*ast.NameOfExpr]string{},
		ReflectTypes:   map[*ast.ReflectExpr]*types.Type{},
		CatchTypes:     map[*ast.CatchClause]*types.Type{},
		Diag:           list,
	}
}
