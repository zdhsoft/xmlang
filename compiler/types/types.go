// Package types implements the xmcpp semantic type system.
package types

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Kind identifies a semantic type.
type Kind int

const (
	KindInvalid Kind = iota
	KindVoid
	KindBool
	KindInt
	KindUint
	KindF64
	KindChar
	KindByte
	KindString
	KindBuffer
	KindChan
	KindDecimal
	KindNil
	KindUnknown
	KindPointer
	KindArray
	KindVector
	KindMap
	KindSet
	KindOptional
	KindTuple // multi-return [T1, T2]
	KindFunc
	KindStruct
	KindClass
	KindInterface
	KindEnum
	KindType // type value in expression position
	KindRange
)

// Type is a semantic type. Structs are immutable after construction.
type Type struct {
	Kind       Kind
	Name       string  // named user types, or builtin display
	Args       []*Type // generic arguments: vector<T>, map<K,V>, chan<T>
	ChanDir    int     // 0 bidirectional, 1 receive-only, 2 send-only
	Elem       *Type   // pointer/optional/vector element
	Key        *Type   // map key
	Val        *Type   // map value
	ArrayLen   int     // fixed array length
	TupleElems []*Type // tuple/multi-return elements
	ParamTypes []*Type // function params
	Result     *Type   // function result
	Decl       *ast.ClassDecl
	EnumDecl   *ast.EnumDecl
	Fields     []*Field
	Methods    map[string][]*Method
	// Builtin type identity.
	IsString bool
	IsError  bool
	// Generic instance metadata.
	GenericOf string
	// DeclType is the checker-side declaration for user named types.
	DeclType any
}

// Field describes a semantic struct/class field.
type Field struct {
	Name       string
	Type       *Type
	Access     string
	Tags       map[string]string
	Decorators []ast.Decorator
	Owner      *Type
	Decl       *ast.FieldDecl
	Index      int
}

// Param describes a function parameter.
type Param struct {
	Name     string
	Type     *Type
	Variadic bool
}

// Method describes a class/interface method.
type Method struct {
	Name        string
	Decl        *ast.FuncDecl
	Owner       *Type
	Params      []Param
	Result      *Type
	IsCtor      bool
	IsDtor      bool
	IsStatic    bool
	ConstMethod bool
	IsAsync     bool
	Operator    string
}

var (
	Void     = &Type{Kind: KindVoid, Name: "void"}
	Bool     = &Type{Kind: KindBool, Name: "bool"}
	I8       = &Type{Kind: KindInt, Name: "i8"}
	I16      = &Type{Kind: KindInt, Name: "i16"}
	I32      = &Type{Kind: KindInt, Name: "i32"}
	I64      = &Type{Kind: KindInt, Name: "i64"}
	I128     = &Type{Kind: KindInt, Name: "i128"}
	U8       = &Type{Kind: KindUint, Name: "u8"}
	U16      = &Type{Kind: KindUint, Name: "u16"}
	U32      = &Type{Kind: KindUint, Name: "u32"}
	U64      = &Type{Kind: KindUint, Name: "u64"}
	U128     = &Type{Kind: KindUint, Name: "u128"}
	Byte     = &Type{Kind: KindByte, Name: "byte"}
	Char     = &Type{Kind: KindChar, Name: "char"}
	F64      = &Type{Kind: KindF64, Name: "f64"}
	String   = &Type{Kind: KindString, Name: "string", IsString: true}
	Buffer   = &Type{Kind: KindBuffer, Name: "buffer"}
	Decimal  = &Type{Kind: KindDecimal, Name: "decimal"}
	Nil      = &Type{Kind: KindNil, Name: "nil"}
	Unknown  = &Type{Kind: KindUnknown, Name: "unknown"}
	Error    = &Type{Kind: KindInterface, Name: "error", IsError: true}
	ErrorInt = &Type{Kind: KindInt, Name: "i32"}
)

var builtins = map[string]*Type{
	"void": Void, "bool": Bool,
	"i8": I8, "i16": I16, "i32": I32, "i64": I64, "i128": I128,
	"u8": U8, "u16": U16, "u32": U32, "u64": U64, "u128": U128,
	"byte": Byte, "char": Char, "f64": F64, "string": String, "buffer": Buffer, "decimal": Decimal,
	"nil": Nil, "unknown": Unknown, "error": Error,
	"auto": Unknown,
}

// DeprecatedIntegerNames maps forbidden generic integer aliases to the
// corresponding fixed-width type so callers can emit a diagnostic.
var DeprecatedIntegerNames = map[string]*Type{
	"int":  I32,
	"uint": U32,
}

// Builtin looks up a built-in type name.
func Builtin(name string) *Type {
	return builtins[name]
}

// IsBuiltinName reports whether name is a built-in type keyword.
func IsBuiltinName(name string) bool {
	_, ok := builtins[name]
	return ok
}

// Pointer returns T*.
func Pointer(elem *Type) *Type {
	return &Type{Kind: KindPointer, Elem: elem, Name: xm.StringCat(elem.String(), "*")}
}

// Vector returns vector<T>.
func Vector(elem *Type) *Type {
	return &Type{Kind: KindVector, Name: "vector", Elem: elem, Args: []*Type{elem}}
}

// Array returns array<T, N>.
func Array(elem *Type, n int) *Type {
	return &Type{Kind: KindArray, Name: "array", Elem: elem, ArrayLen: n, Args: []*Type{elem}}
}

// Map returns map<K, V>.
func Map(key, val *Type) *Type {
	return &Type{Kind: KindMap, Name: "map", Key: key, Val: val, Args: []*Type{key, val}}
}

// Set returns set<T>.
func Set(elem *Type) *Type {
	return &Type{Kind: KindSet, Name: "set", Elem: elem, Args: []*Type{elem}}
}

// Optional returns optional<T>.
func Optional(elem *Type) *Type {
	if elem == nil {
		elem = Unknown
	}
	return &Type{Kind: KindOptional, Name: "optional", Elem: elem, Args: []*Type{elem}}
}

const (
	ChanBoth = 0
	ChanRecv = 1
	ChanSend = 2
)

// Chan returns chan<T> with the given direction.
func Chan(elem *Type, dir int) *Type {
	if elem == nil {
		elem = Unknown
	}
	name := "chan"
	if dir == ChanRecv {
		name = "<-chan"
	} else if dir == ChanSend {
		name = "chan<-"
	}
	return &Type{Kind: KindChan, Name: name, Elem: elem, Args: []*Type{elem}, ChanDir: dir}
}

// Tuple returns [T1, T2, ...].
func Tuple(elems []*Type) *Type {
	return &Type{Kind: KindTuple, TupleElems: elems, Args: elems}
}

// FuncType builds a function type.
func FuncType(params []*Type, result *Type) *Type {
	return &Type{Kind: KindFunc, ParamTypes: params, Result: result}
}

// TypeValue wraps a type for expression-position type names like `vector<int>`.
func TypeValue(t *Type) *Type {
	return &Type{Kind: KindType, Elem: t, Name: t.String()}
}

// PointerTo is an alias for Pointer.
func PointerTo(elem *Type) *Type { return Pointer(elem) }

// OptionalTo is an alias for Optional.
func OptionalTo(elem *Type) *Type { return Optional(elem) }

// VectorOf is an alias for Vector.
func VectorOf(elem *Type) *Type { return Vector(elem) }

// ArrayOf is an alias for Array.
func ArrayOf(elem *Type, n int) *Type { return Array(elem, n) }

// MapOf is an alias for Map.
func MapOf(k, v *Type) *Type { return Map(k, v) }

// SetOf is an alias for Set.
func SetOf(elem *Type) *Type { return Set(elem) }

// ChanTo is an alias for Chan.
func ChanTo(elem *Type) *Type { return Chan(elem, ChanBoth) }

// SizeOf returns a conservative byte size for value types (used by sizeof).
func SizeOf(t *Type) int64 {
	if t == nil {
		return 0
	}
	switch t.Kind {
	case KindBool, KindByte:
		return 1
	case KindInt, KindUint:
		switch t.IntBits() {
		case 8:
			return 1
		case 16:
			return 2
		case 32:
			return 4
		case 64:
			return 8
		case 128:
			return 16
		}
		return 8
	case KindChar, KindF64:
		return 8
	case KindPointer, KindString, KindBuffer, KindChan, KindVector, KindMap, KindSet, KindArray, KindOptional, KindStruct, KindClass, KindInterface, KindFunc, KindDecimal, KindEnum:
		return 8
	}
	return 0
}

// IsNumeric reports whether t is an integer or float type.
func (t *Type) IsNumeric() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindInt, KindUint, KindF64, KindByte, KindChar, KindDecimal:
		return true
	}
	return false
}

func (t *Type) IsInteger() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindInt, KindUint, KindByte, KindChar:
		return true
	case KindEnum:
		return true
	}
	return false
}

func (t *Type) IsFloat() bool { return t != nil && t.Kind == KindF64 }

func (t *Type) IsSigned() bool {
	return t != nil && t.Kind == KindInt
}

func (t *Type) IsReference() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindString, KindBuffer, KindChan, KindDecimal, KindArray, KindVector, KindMap, KindSet, KindOptional, KindUnknown,
		KindStruct, KindClass, KindInterface, KindFunc, KindPointer:
		return true
	}
	return false
}

// IsNilable reports whether nil can be assigned/comparing to this type.
func (t *Type) IsNilable() bool {
	if t == nil {
		return true
	}
	if t.Kind == KindNil {
		return true
	}
	if t.IsReference() {
		return true
	}
	if t.Kind == KindType {
		return t.Elem != nil && t.Elem.IsReference()
	}
	return false
}

func (t *Type) IsTruthy() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindBool:
		return true
	case KindOptional, KindPointer:
		return true
	}
	return t.IsReference()
}

func (t *Type) Element() *Type {
	if t == nil {
		return Unknown
	}
	switch t.Kind {
	case KindVector, KindArray, KindSet, KindOptional, KindChan:
		return t.Elem
	case KindMap:
		return t.Val
	}
	return Unknown
}

// Equal reports structural type identity.
func Equal(a, b *Type) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == KindString || a.Kind == KindBuffer || a.Kind == KindDecimal {
		return true
	}
	if a.Kind == KindChan && a.ChanDir != b.ChanDir {
		return false
	}
	// User-declared types are identified by their declaration.
	if a.DeclType != nil || b.DeclType != nil {
		if a.DeclType != b.DeclType {
			return false
		}
	}
	if a.Name != b.Name {
		return false
	}
	if a.ArrayLen != b.ArrayLen {
		return false
	}
	if len(a.Args) != len(b.Args) {
		return false
	}
	for i := range a.Args {
		if !Equal(a.Args[i], b.Args[i]) {
			return false
		}
	}
	if a.Elem != nil || b.Elem != nil {
		if a.Elem == nil || b.Elem == nil || !Equal(a.Elem, b.Elem) {
			return false
		}
	}
	if a.Key != nil || b.Key != nil {
		if a.Key == nil || b.Key == nil || !Equal(a.Key, b.Key) || !Equal(a.Val, b.Val) {
			return false
		}
	}
	if len(a.TupleElems) != len(b.TupleElems) {
		return false
	}
	for i := range a.TupleElems {
		if !Equal(a.TupleElems[i], b.TupleElems[i]) {
			return false
		}
	}
	if a.Kind == KindFunc {
		if len(a.ParamTypes) != len(b.ParamTypes) {
			return false
		}
		for i := range a.ParamTypes {
			if !Equal(a.ParamTypes[i], b.ParamTypes[i]) {
				return false
			}
		}
		if (a.Result == nil) != (b.Result == nil) {
			return false
		}
		if a.Result != nil && !Equal(a.Result, b.Result) {
			return false
		}
	}
	return true
}

func (t *Type) IsBuiltin() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case KindVoid, KindBool, KindInt, KindUint, KindF64, KindChar, KindByte, KindString, KindBuffer, KindChan, KindDecimal, KindNil, KindUnknown:
		return true
	case KindVector, KindArray, KindMap, KindSet, KindOptional, KindPointer:
		return true
	case KindInterface:
		return t.IsError || t.Name == "error"
	}
	return false
}

func (t *Type) String() string {
	if t == nil {
		return "<nil>"
	}
	switch t.Kind {
	case KindPointer:
		return t.Elem.String() + "*"
	case KindVector:
		return xm.StringCat("vector<", t.Elem.String(), ">")
	case KindArray:
		return xm.StringCat("array<", t.Elem.String(), ", ", xm.I(t.ArrayLen), ">")
	case KindMap:
		return xm.StringCat("map<", t.Key.String(), ", ", t.Val.String(), ">")
	case KindSet:
		return xm.StringCat("set<", t.Elem.String(), ">")
	case KindOptional:
		return xm.StringCat("optional<", t.Elem.String(), ">")
	case KindChan:
		if t.ChanDir == ChanRecv {
			return xm.StringCat("<-chan<", t.Elem.String(), ">")
		}
		if t.ChanDir == ChanSend {
			return xm.StringCat("chan<-<", t.Elem.String(), ">")
		}
		return xm.StringCat("chan<", t.Elem.String(), ">")
	case KindBuffer:
		return "buffer"
	case KindTuple:
		parts := make([]string, len(t.TupleElems))
		for i, e := range t.TupleElems {
			parts[i] = e.String()
		}
		return xm.StringCat("[", strings.Join(parts, ", "), "]")
	case KindFunc:
		parts := make([]string, len(t.ParamTypes))
		for i, p := range t.ParamTypes {
			parts[i] = p.String()
		}
		if t.Result != nil && t.Result.Kind != KindVoid {
			return xm.StringCat("(", strings.Join(parts, ", "), ") -> ", t.Result.String())
		}
		return xm.StringCat("(", strings.Join(parts, ", "), ") -> void")
	}
	if t.Name != "" {
		if len(t.Args) > 0 && t.Kind != KindClass && t.Kind != KindStruct {
			parts := make([]string, len(t.Args))
			for i, a := range t.Args {
				parts[i] = a.String()
			}
			return xm.StringCat(t.Name, "<", strings.Join(parts, ", "), ">")
		}
		return t.Name
	}
	return "?"
}

// IntBits returns the bit width of integer types.
func (t *Type) IntBits() int {
	if t == nil {
		return 32
	}
	switch t.Name {
	case "i8", "u8", "byte":
		return 8
	case "i16", "u16":
		return 16
	case "i64", "u64":
		return 64
	case "i128", "u128":
		return 128
	case "char":
		return 32
	}
	switch t.Kind {
	case KindByte:
		return 8
	case KindChar:
		return 32
	}
	return 32
}

// IntRange returns inclusive bounds for an integer type.
func (t *Type) IntRange() (low, high int64) {
	bits := t.IntBits()
	if bits >= 64 {
		if t.Kind == KindUint || t.Kind == KindByte {
			return -9223372036854775808, 9223372036854775807
		}
		return -9223372036854775808, 9223372036854775807
	}
	if t.Kind == KindUint || t.Kind == KindByte || t.Kind == KindChar {
		return 0, (int64(1) << uint(bits)) - 1
	}
	return -(int64(1) << uint(bits-1)), (int64(1) << uint(bits-1)) - 1
}

// FromTypeRef converts a syntactic TypeRef into a semantic Type in the
// context of a type resolver callback for named types.
func FromTypeRef(ref *ast.TypeRef, resolve func(name string, args []*Type) *Type, list *diag.List, file string) *Type {
	if ref == nil {
		return Unknown
	}
	var base *Type
	switch ref.Kind {
	case ast.TypePointer:
		elem := FromTypeRef(ref.Elem, resolve, list, file)
		return Pointer(elem)
	case ast.TypeTuple:
		elems := make([]*Type, len(ref.Args))
		for i, a := range ref.Args {
			elems[i] = FromTypeRef(a, resolve, list, file)
		}
		return Tuple(elems)
	case ast.TypeFunc:
		var params []*Type
		for _, p := range ref.ParamTypes {
			params = append(params, FromTypeRef(p, resolve, list, file))
		}
		res := Void
		if ref.Result != nil {
			res = FromTypeRef(ref.Result, resolve, list, file)
		}
		return FuncType(params, res)
	case ast.TypeUnknown:
		base = Unknown
	case ast.TypeOptional:
		base = Optional(FromTypeRef(ref.Elem, resolve, list, file))
	default:
		name := ref.Name
		if name == "array" {
			// array<T, N>: second argument is an integer length, not a type.
			var elem *Type
			if len(ref.Args) >= 1 {
				elem = FromTypeRef(ref.Args[0], resolve, list, file)
			} else {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "array expects a type and a length, e.g. array<int, 4>")
				elem = Unknown
			}
			if len(ref.Args) != 2 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "array expects a type and a length, e.g. array<int, 4>")
			}
			base = Array(elem, arrayLenOf(ref))
			if ref.Ptr {
				base = Pointer(base)
			}
			if ref.Optional {
				base = Optional(base)
			}
			return base
		}
		var args []*Type
		for _, a := range ref.Args {
			args = append(args, FromTypeRef(a, resolve, list, file))
		}
		switch name {
		case "vector":
			if len(args) != 1 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "vector expects exactly 1 type argument")
				base = Vector(Unknown)
			} else {
				base = Vector(args[0])
			}
		case "map":
			if len(args) != 2 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "map expects exactly 2 type arguments")
				base = Map(Unknown, Unknown)
			} else {
				base = Map(args[0], args[1])
			}
		case "set":
			if len(args) != 1 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "set expects exactly 1 type argument")
				base = Set(Unknown)
			} else {
				base = Set(args[0])
			}
		case "optional":
			if len(args) != 1 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "optional expects exactly 1 type argument")
				base = Optional(Unknown)
			} else {
				base = Optional(args[0])
			}
		case "chan", "<-chan", "chan<-":
			dir := ChanBoth
			if ref.Name == "<-chan" {
				dir = ChanRecv
			} else if ref.Name == "chan<-" {
				dir = ChanSend
			}
			if len(args) != 1 {
				list.Errorf(file, ref.Span().Start.Line, ref.Span().Start.Col, "chan expects exactly 1 type argument")
				base = Chan(Unknown, dir)
			} else {
				base = Chan(args[0], dir)
			}
		default:
			if b := Builtin(name); b != nil {
				base = b
			} else if resolve != nil {
				base = resolve(name, args)
			} else {
				base = &Type{Kind: KindClass, Name: name, Args: args}
			}
		}
	}
	if ref.Ptr {
		base = Pointer(base)
	}
	if ref.Optional {
		base = Optional(base)
	}
	return base
}

// arrayLenOf extracts the integer length from the second generic argument.
// The parser stores it as an Ident whose Name is the decimal text (or a type
// ref built by parseTypeRef), so we parse the name as an integer.
func arrayLenOf(ref *ast.TypeRef) int {
	if len(ref.Args) < 2 {
		return 0
	}
	n := 0
	for _, c := range ref.Args[1].Name {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// Pos returns the start position for a TypeRef.

// Pos helper exported for diagnostics callers.
func (t *Type) Pos() ast.Pos { return ast.Pos{} }
