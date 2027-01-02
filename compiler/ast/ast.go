// Package ast defines the syntax tree shared by the xmcpp front end,
// type checker, desugarer and code generator.
package ast

// Pos is a source position. File is the path used in diagnostics.
type Pos struct {
	File   string
	Line   int
	Col    int
	Offset int
	Len    int
}

// Span is a half-open source range [Start, End).
type Span struct {
	Start Pos
	End   Pos
}

func (s Span) Merge(other Span) Span {
	if other.Start.Line == 0 || (s.Start.Line != 0 && other.Start.Offset < s.Start.Offset) {
		return Span{Start: s.Start, End: other.End}
	}
	if other.End.Offset > s.End.Offset {
		return Span{Start: s.Start, End: other.End}
	}
	if s.Start.Line == 0 {
		return other
	}
	return s
}

// Node is implemented by every AST node.
type Node interface {
	Span() Span
}

type Decl interface {
	Node
	declNode()
}

type Stmt interface {
	Node
	stmtNode()
}

type Expr interface {
	Node
	exprNode()
}

type Base struct {
	Range Span
}

func (b Base) Span() Span { return b.Range }

func at(s Span) Base { return Base{Range: s} }

// ---------------------------------------------------------------------------
// File and module declarations
// ---------------------------------------------------------------------------

type File struct {
	Base
	Path      string
	Module    string
	Imports   []*ImportDecl
	Decls     []Decl
	Exports   []*ExportDecl
	AllDecls  []Decl // including imported modules' public declarations (filled by resolver)
	SourceDir string
}

func (*File) declNode() {}

type ImportItem struct {
	Name  string
	Alias string
	Span  Span
}

type ImportDecl struct {
	Base
	Path      string
	Alias     string
	Selective bool
	Items     []ImportItem
}

func (*ImportDecl) declNode() {}

// Decorator is compile-time metadata attached to declarations and fields.
type Decorator struct {
	Base
	Name string
	Args []Expr
}

type TypeParam struct {
	Base
	Name        string
	Constraints []string // built-in constraint names from a `where` clause
}

type Param struct {
	Base
	Name     string
	Type     *TypeRef
	Variadic bool
	Default  Expr
}

type InitItem struct {
	Name string
	Args []Expr
	Span Span
}

// FuncDecl represents free functions, methods, constructors and destructors.
type FuncDecl struct {
	Base
	Name         string
	Receiver     string // enclosing class/struct name for methods
	Params       []Param
	ReturnType   *TypeRef
	TypeParams   []TypeParam
	Body         *BlockStmt
	Async        bool
	Extern       bool
	Export       bool
	Static       bool
	ConstMethod  bool
	Virtual      bool
	Override     bool
	Final        bool
	Operator     string // for operator overloads
	Access       string // public/protected/private
	Decorators   []Decorator
	InitList     []InitItem
	IsCtor       bool
	IsDtor       bool
	DestructorNm string
	Forward      bool
	Where        map[string][]string
	ModName      string
	Builtin      string // for builtins like println
}

func (*FuncDecl) declNode() {}

type FieldDecl struct {
	Base
	Name       string
	Type       *TypeRef
	Init       Expr
	Static     bool
	Const      bool
	Access     string
	Tags       map[string]string
	Decorators []Decorator
}

func (*FieldDecl) declNode() {}

type VarDecl struct {
	Base
	Name       string
	Type       *TypeRef
	Init       Expr
	Const      bool
	Auto       bool
	Short      bool
	Export     bool
	Static     bool
	AutoType   bool
	Decorators []Decorator
	Tags       map[string]string
}

func (*VarDecl) declNode() {}

type TypeAliasDecl struct {
	Base
	Name       string
	Target     *TypeRef
	Export     bool
	Decorators []Decorator
}

func (*TypeAliasDecl) declNode() {}

type EnumMember struct {
	Base
	Name  string
	Value Expr
}

type EnumDecl struct {
	Base
	Name       string
	Underlying *TypeRef
	Members    []EnumMember
	Export     bool
	Decorators []Decorator
}

func (*EnumDecl) declNode() {}

// ClassDecl covers class, struct and interface declarations.
type ClassDecl struct {
	Base
	Name         string
	Kind         string // class | struct | interface
	TypeParams   []TypeParam
	BaseClass    *TypeRef
	Interfaces   []*TypeRef
	Fields       []*FieldDecl
	Methods      []*FuncDecl
	Constructors []*FuncDecl
	Destructor   *FuncDecl
	StaticFields []*FieldDecl
	Inits        []*InitBlock
	Access       string
	Export       bool
	Final        bool
	Decorators   []Decorator
	Where        map[string][]string
	ModName      string
	// Resolved in checker
	BuiltinInterface string
}

func (*ClassDecl) declNode() {}

// InitBlock is an instance initializer that runs after field initialization
// and before a constructor body.
type InitBlock struct {
	Base
	Body *BlockStmt
}

func (*InitBlock) declNode() {}

type ExportItem struct {
	Name  string
	Alias string
	Span  Span
}

type ExportDecl struct {
	Base
	Items []ExportItem
}

func (*ExportDecl) declNode() {}

// ---------------------------------------------------------------------------
// Type syntax
// ---------------------------------------------------------------------------

type TypeKind int

const (
	TypeNamed TypeKind = iota
	TypePointer
	TypeArray // fixed array<T, N>
	TypeTuple // [T1, T2] multi-return / tuple
	TypeFunc
	TypeOptional
	TypeUnknown
)

type TypeRef struct {
	Base
	Kind     TypeKind
	Name     string
	Args     []*TypeRef
	Elem     *TypeRef
	Length   int
	Ptr      bool
	Shared   bool
	Mut      bool
	Optional bool
	// Function type params for TypeFunc
	ParamTypes []*TypeRef
	Result     *TypeRef
}

// ---------------------------------------------------------------------------
// Statements
// ---------------------------------------------------------------------------

type BlockStmt struct {
	Base
	Stmts []Stmt
	Label string
}

func (*BlockStmt) stmtNode() {}

type EmptyStmt struct{ Base }

func (*EmptyStmt) stmtNode() {}

type ExprStmt struct {
	Base
	X Expr
}

func (*ExprStmt) stmtNode() {}

type DeclStmt struct {
	Base
	Decl Decl
}

func (*DeclStmt) stmtNode() {}

type LabeledStmt struct {
	Base
	Label string
	Stmt  Stmt
}

func (*LabeledStmt) stmtNode() {}

type InitVar struct {
	Decl *VarDecl
}

type IfStmt struct {
	Base
	Cond    Expr
	Init    *VarDecl // if (auto n = expr) or if (int n = expr)
	Then    Stmt
	Else    Stmt
	HasElse bool
}

func (*IfStmt) stmtNode() {}

type WhileStmt struct {
	Base
	Cond Expr
	Body Stmt
}

func (*WhileStmt) stmtNode() {}

type DoWhileStmt struct {
	Base
	Body Stmt
	Cond Expr
}

func (*DoWhileStmt) stmtNode() {}

type ForStmt struct {
	Base
	Init Stmt
	Cond Expr
	Step Expr
	Body Stmt
}

func (*ForStmt) stmtNode() {}

type RangeForStmt struct {
	Base
	Decl     *VarDecl
	Names    []string // positional destructuring for map entries
	Iterable Expr
	Body     Stmt
}

func (*RangeForStmt) stmtNode() {}

type CaseClause struct {
	Base
	Exprs   []Expr // nil for default
	Default bool
	Body    []Stmt
}

type SwitchStmt struct {
	Base
	Expr  Expr
	Init  *VarDecl
	Cases []CaseClause
}

func (*SwitchStmt) stmtNode() {}

type BreakStmt struct {
	Base
	Label string
}

func (*BreakStmt) stmtNode() {}

type ContinueStmt struct{ Base }

func (*ContinueStmt) stmtNode() {}

type OutStmt struct {
	Base
	Label string
}

func (*OutStmt) stmtNode() {}

type ReturnStmt struct {
	Base
	Value Expr   // single return value
	Multi []Expr // return [a, b]
}

func (*ReturnStmt) stmtNode() {}

type DeferStmt struct {
	Base
	X Expr
}

func (*DeferStmt) stmtNode() {}

type ThrowStmt struct {
	Base
	X Expr // nil for rethrow `throw;`
}

func (*ThrowStmt) stmtNode() {}

type CatchClause struct {
	Base
	Type *TypeRef // nil for catch (...)
	Name string
	All  bool
	Body *BlockStmt
}

type TryStmt struct {
	Base
	Body    *BlockStmt
	Catches []CatchClause
	Finally *BlockStmt
}

func (*TryStmt) stmtNode() {}

type YieldStmt struct{ Base }

func (*YieldStmt) stmtNode() {}

// SendStmt is `ch <- value;`.
type SendStmt struct {
	Base
	Chan  Expr
	Value Expr
}

func (*SendStmt) stmtNode() {}

// GoStmt is `go expr;`.
type GoStmt struct {
	Base
	Call Expr
}

func (*GoStmt) stmtNode() {}

// SelectCase is one select arm.
type SelectCase struct {
	Base
	Default   bool
	Send      bool
	Chan      Expr
	Value     Expr // send value, or receive assignment dest
	Names     []string
	CommaOk   bool
	Decl      bool
	Body      []Stmt
}

// SelectStmt is `select { case ... }`.
type SelectStmt struct {
	Base
	Cases []SelectCase
}

func (*SelectStmt) stmtNode() {}

// DestructureStmt is `auto [a, b] = expr` or `auto {x, y} = obj`.
type DestructureStmt struct {
	Base
	Object bool // true for {name, age}
	Names  []string
	Fields []string // for object destructuring; same as Names when omitted
	Type   *TypeRef
	Value  Expr
	Const  bool
	Assign bool // plain assignment destructuring instead of declaration
}

func (*DestructureStmt) stmtNode() {}

// ---------------------------------------------------------------------------
// Expressions
// ---------------------------------------------------------------------------

type Ident struct {
	Base
	Name     string
	TypeArgs []*TypeRef
	// Filled by checker
	Resolved any
}

func (*Ident) exprNode() {}

type IntLit struct {
	Base
	Raw    string
	Value  string // normalized digits without underscores
	Suffix string // "" i8 i16 i32 i64 i128 u u8 ...
	Radix  int    // 10, 16, 2, 8
}

func (*IntLit) exprNode() {}

type FloatLit struct {
	Base
	Raw   string
	Value string
}

func (*FloatLit) exprNode() {}

type BoolLit struct {
	Base
	Value bool
}

func (*BoolLit) exprNode() {}

type CharLit struct {
	Base
	Raw   string
	Value rune
}

func (*CharLit) exprNode() {}

type StringLit struct {
	Base
	Raw   string
	Value string
}

func (*StringLit) exprNode() {}

type NilLit struct{ Base }

func (*NilLit) exprNode() {}

type TemplateExpr struct {
	Base
	Parts []Expr // StringLit for literal chunks, arbitrary expr for ${...}
}

func (*TemplateExpr) exprNode() {}

type UnaryExpr struct {
	Base
	Op string // ! - + * & ~ ++ --
	X  Expr
}

func (*UnaryExpr) exprNode() {}

type UpdateExpr struct {
	Base
	Op      string // ++ --
	X       Expr
	Postfix bool
}

func (*UpdateExpr) exprNode() {}

type BinaryExpr struct {
	Base
	Op string
	L  Expr
	R  Expr
}

func (*BinaryExpr) exprNode() {}

type AssignExpr struct {
	Base
	Op string // = += ...
	L  Expr
	R  Expr
}

func (*AssignExpr) exprNode() {}

type TernaryExpr struct {
	Base
	Cond Expr
	Then Expr
	Else Expr
}

func (*TernaryExpr) exprNode() {}

type CallArg struct {
	Name   string // reserved for future named args
	Value  Expr
	Spread bool
	Span   Span
}

type CallExpr struct {
	Base
	Fun      Expr
	Args     []CallArg
	TypeArgs []*TypeRef
	// For constructor / init-list call syntax: `Point{...}` parsed as CallExpr with Init != nil
	Init *InitListExpr
}

func (*CallExpr) exprNode() {}

type InitElem struct {
	Value  Expr
	Spread bool
}

type InitListExpr struct {
	Base
	Type  *TypeRef // optional explicit type written before { ... }
	Elems []InitElem
}

func (*InitListExpr) exprNode() {}

type IndexExpr struct {
	Base
	X     Expr
	Index Expr
}

func (*IndexExpr) exprNode() {}

type MemberExpr struct {
	Base
	X        Expr
	Name     string
	Optional bool // ?.
	Arrow    bool // ->
	Scope    bool // ::
	TypeArgs []*TypeRef
}

func (*MemberExpr) exprNode() {}

// MemberRefExpr is `obj.*ref`.
type MemberRefExpr struct {
	Base
	X   Expr
	Ref Expr
}

func (*MemberRefExpr) exprNode() {}

type RangeExpr struct {
	Base
	Start     Expr
	End       Expr
	Inclusive bool
}

func (*RangeExpr) exprNode() {}

type SpreadExpr struct {
	Base
	X Expr
}

func (*SpreadExpr) exprNode() {}

type AwaitExpr struct {
	Base
	X Expr
}

func (*AwaitExpr) exprNode() {}

// RecvExpr is `<-ch`. CommaOk is set when used as `auto [v, ok] = <-ch`.
type RecvExpr struct {
	Base
	X       Expr
	CommaOk bool
}

func (*RecvExpr) exprNode() {}

type NameOfExpr struct {
	Base
	X Expr
}

func (*NameOfExpr) exprNode() {}

type ReflectExpr struct {
	Base
	X      Expr
	Type   *TypeRef // set when reflect(Type)
	IsType bool
}

func (*ReflectExpr) exprNode() {}

type Capture struct {
	Name     string
	ByRef    bool
	This     bool
	AllRef   bool
	AllValue bool
}

type LambdaExpr struct {
	Base
	Captures   []Capture
	Params     []Param
	ReturnType *TypeRef
	Body       *BlockStmt
	Async      bool
}

func (*LambdaExpr) exprNode() {}

// GroupExpr preserves explicit parentheses when useful for diagnostics.
type GroupExpr struct {
	Base
	X Expr
}

func (*GroupExpr) exprNode() {}

// TypeExpr is an identifier-like type used in expression position
// (e.g. `max<i32>(...)`, `Promise<i32>.resolve`, `string(x)`).
type TypeExprNode struct {
	Base
	Type *TypeRef
}

func (*TypeExprNode) exprNode() {}

// Placeholder used for error recovery.
type BadExpr struct{ Base }

func (*BadExpr) exprNode() {}

// Walk calls fn for every node in pre-order. Returning false stops the walk.
func Walk(n Node, fn func(Node) bool) {
	if n == nil || !fn(n) {
		return
	}
	switch x := n.(type) {
	case *File:
		for _, imp := range x.Imports {
			Walk(imp, fn)
		}
		for _, d := range x.Decls {
			Walk(d, fn)
		}
	case *FuncDecl:
		for i := range x.Params {
			if x.Params[i].Type != nil {
				Walk(x.Params[i].Type, fn)
			}
		}
		if x.ReturnType != nil {
			Walk(x.ReturnType, fn)
		}
		if x.Body != nil {
			Walk(x.Body, fn)
		}
	case *ClassDecl:
		for _, f := range x.Fields {
			Walk(f, fn)
		}
		for _, m := range x.Methods {
			Walk(m, fn)
		}
		for _, c := range x.Constructors {
			Walk(c, fn)
		}
		if x.Destructor != nil {
			Walk(x.Destructor, fn)
		}
		for _, ib := range x.Inits {
			if ib != nil && ib.Body != nil {
				Walk(ib.Body, fn)
			}
		}
	case *FieldDecl:
		if x.Type != nil {
			Walk(x.Type, fn)
		}
		if x.Init != nil {
			Walk(x.Init, fn)
		}
	case *VarDecl:
		if x.Type != nil {
			Walk(x.Type, fn)
		}
		if x.Init != nil {
			Walk(x.Init, fn)
		}
	case *BlockStmt:
		for _, s := range x.Stmts {
			Walk(s, fn)
		}
	case *IfStmt:
		if x.Init != nil {
			Walk(x.Init, fn)
		}
		if x.Cond != nil {
			Walk(x.Cond, fn)
		}
		if x.Then != nil {
			Walk(x.Then, fn)
		}
		if x.Else != nil {
			Walk(x.Else, fn)
		}
	case *WhileStmt:
		if x.Cond != nil {
			Walk(x.Cond, fn)
		}
		if x.Body != nil {
			Walk(x.Body, fn)
		}
	case *DoWhileStmt:
		if x.Body != nil {
			Walk(x.Body, fn)
		}
		if x.Cond != nil {
			Walk(x.Cond, fn)
		}
	case *ForStmt:
		if x.Init != nil {
			Walk(x.Init, fn)
		}
		if x.Cond != nil {
			Walk(x.Cond, fn)
		}
		if x.Step != nil {
			Walk(x.Step, fn)
		}
		if x.Body != nil {
			Walk(x.Body, fn)
		}
	case *RangeForStmt:
		if x.Decl != nil {
			Walk(x.Decl, fn)
		}
		if x.Iterable != nil {
			Walk(x.Iterable, fn)
		}
		if x.Body != nil {
			Walk(x.Body, fn)
		}
	case *SwitchStmt:
		if x.Expr != nil {
			Walk(x.Expr, fn)
		}
		for i := range x.Cases {
			for _, e := range x.Cases[i].Exprs {
				Walk(e, fn)
			}
			for _, s := range x.Cases[i].Body {
				Walk(s, fn)
			}
		}
	case *ReturnStmt:
		if x.Value != nil {
			Walk(x.Value, fn)
		}
		for _, e := range x.Multi {
			Walk(e, fn)
		}
	case *DeferStmt:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *ThrowStmt:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *TryStmt:
		if x.Body != nil {
			Walk(x.Body, fn)
		}
		for i := range x.Catches {
			if x.Catches[i].Body != nil {
				Walk(x.Catches[i].Body, fn)
			}
		}
		if x.Finally != nil {
			Walk(x.Finally, fn)
		}
	case *DestructureStmt:
		if x.Value != nil {
			Walk(x.Value, fn)
		}
	case *SendStmt:
		if x.Chan != nil {
			Walk(x.Chan, fn)
		}
		if x.Value != nil {
			Walk(x.Value, fn)
		}
	case *GoStmt:
		if x.Call != nil {
			Walk(x.Call, fn)
		}
	case *SelectStmt:
		for i := range x.Cases {
			if x.Cases[i].Chan != nil {
				Walk(x.Cases[i].Chan, fn)
			}
			if x.Cases[i].Value != nil {
				Walk(x.Cases[i].Value, fn)
			}
			for _, s := range x.Cases[i].Body {
				Walk(s, fn)
			}
		}
	case *ExprStmt:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *LabeledStmt:
		if x.Stmt != nil {
			Walk(x.Stmt, fn)
		}
	case *DeclStmt:
		if x.Decl != nil {
			Walk(x.Decl, fn)
		}
	case *UnaryExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *UpdateExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *BinaryExpr:
		if x.L != nil {
			Walk(x.L, fn)
		}
		if x.R != nil {
			Walk(x.R, fn)
		}
	case *AssignExpr:
		if x.L != nil {
			Walk(x.L, fn)
		}
		if x.R != nil {
			Walk(x.R, fn)
		}
	case *TernaryExpr:
		if x.Cond != nil {
			Walk(x.Cond, fn)
		}
		if x.Then != nil {
			Walk(x.Then, fn)
		}
		if x.Else != nil {
			Walk(x.Else, fn)
		}
	case *CallExpr:
		if x.Fun != nil {
			Walk(x.Fun, fn)
		}
		for _, a := range x.Args {
			if a.Value != nil {
				Walk(a.Value, fn)
			}
		}
		if x.Init != nil {
			Walk(x.Init, fn)
		}
	case *InitListExpr:
		for _, e := range x.Elems {
			if e.Value != nil {
				Walk(e.Value, fn)
			}
		}
	case *IndexExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
		if x.Index != nil {
			Walk(x.Index, fn)
		}
	case *MemberExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *MemberRefExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
		if x.Ref != nil {
			Walk(x.Ref, fn)
		}
	case *RangeExpr:
		if x.Start != nil {
			Walk(x.Start, fn)
		}
		if x.End != nil {
			Walk(x.End, fn)
		}
	case *SpreadExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *AwaitExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *RecvExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *NameOfExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *ReflectExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *LambdaExpr:
		if x.Body != nil {
			Walk(x.Body, fn)
		}
	case *GroupExpr:
		if x.X != nil {
			Walk(x.X, fn)
		}
	case *TemplateExpr:
		for _, p := range x.Parts {
			if p != nil {
				Walk(p, fn)
			}
		}
	}
}
