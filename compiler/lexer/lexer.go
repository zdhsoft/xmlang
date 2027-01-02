// Package lexer defines tokens and the xmcpp scanner.
package lexer

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// Kind identifies the lexical class of a token.
type Kind int

const (
	TokEOF Kind = iota
	TokIdent
	TokInt
	TokFloat
	TokChar
	TokString
	TokTemplateRaw // raw contents between backticks (template string or field tag)

	// Literals and keywords
	TokModule
	TokImport
	TokAs
	TokFrom
	TokExport
	TokExtern
	TokStruct
	TokClass
	TokInterface
	TokEnum
	TokType
	TokConst
	TokAuto
	TokVoid
	TokBool
	TokI8
	TokI16
	TokI32
	TokI64
	TokI128
	TokU8
	TokU16
	TokU32
	TokU64
	TokU128
	TokByte
	TokCharType
	TokF64
	TokDecimal
	TokStringType
	TokBufferType
	TokIntType
	TokUintType
	TokArray
	TokVector
	TokMap
	TokSet
	TokOptional
	TokUnknown
	TokErrorType
	TokNil
	TokTrue
	TokFalse
	TokIf
	TokElse
	TokWhile
	TokDo
	TokFor
	TokSwitch
	TokCase
	TokDefault
	TokBreak
	TokContinue
	TokOut
	TokReturn
	TokDefer
	TokTry
	TokCatch
	TokFinally
	TokThrow
	TokThis
	TokSuper
	TokStatic
	TokPublic
	TokProtected
	TokPrivate
	TokOverride
	TokVirtual
	TokFinal
	TokOperator
	TokWhere
	TokGo
	TokChan
	TokSelect
	TokReflect
	TokNameof
	TokImpl
	TokInit

	// Punctuators
	TokLParen
	TokRParen
	TokLBrace
	TokRBrace
	TokLBracket
	TokRBracket
	TokSemicolon
	TokComma
	TokDot
	TokDotDot
	TokDotDotEq
	TokEllipsis
	TokColon
	TokColonColon
	TokColonEq
	TokQuestion
	TokQuestionDot
	TokQuestionQuestion
	TokArrow
	TokRecv
	TokAt

	TokAssign
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokPercent
	TokAmp
	TokPipe
	TokCaret
	TokTilde
	TokBang
	TokShl
	TokShr
	TokEqEq
	TokNotEq
	TokLt
	TokLe
	TokGt
	TokGe
	TokAndAnd
	TokOrOr

	TokPlusEq
	TokMinusEq
	TokStarEq
	TokSlashEq
	TokPercentEq
	TokAmpEq
	TokPipeEq
	TokCaretEq
	TokShlEq
	TokShrEq
	TokPlusPlus
	TokMinusMinus
	TokStarDot
)

var keywords = map[string]Kind{
	"module":    TokModule,
	"import":    TokImport,
	"as":        TokAs,
	"from":      TokFrom,
	"export":    TokExport,
	"extern":    TokExtern,
	"struct":    TokStruct,
	"class":     TokClass,
	"interface": TokInterface,
	"enum":      TokEnum,
	"type":      TokType,
	"const":     TokConst,
	"auto":      TokAuto,
	"void":      TokVoid,
	"bool":      TokBool,
	"i8":        TokI8,
	"i16":       TokI16,
	"i32":       TokI32,
	"i64":       TokI64,
	"i128":      TokI128,
	"u8":        TokU8,
	"u16":       TokU16,
	"u32":       TokU32,
	"u64":       TokU64,
	"u128":      TokU128,
	"byte":      TokByte,
	"char":      TokCharType,
	"f64":       TokF64,
	"decimal":   TokDecimal,
	"string":    TokStringType,
	"buffer":    TokBufferType,
	"array":     TokArray,
	"vector":    TokVector,
	"map":       TokMap,
	"set":       TokSet,
	"optional":  TokOptional,
	"unknown":   TokUnknown,
	"error":     TokErrorType,
	"nil":       TokNil,
	"true":      TokTrue,
	"false":     TokFalse,
	"if":        TokIf,
	"else":      TokElse,
	"while":     TokWhile,
	"do":        TokDo,
	"for":       TokFor,
	"switch":    TokSwitch,
	"case":      TokCase,
	"default":   TokDefault,
	"break":     TokBreak,
	"continue":  TokContinue,
	"out":       TokOut,
	"return":    TokReturn,
	"defer":     TokDefer,
	"try":       TokTry,
	"catch":     TokCatch,
	"finally":   TokFinally,
	"throw":     TokThrow,
	"this":      TokThis,
	"super":     TokSuper,
	"static":    TokStatic,
	"public":    TokPublic,
	"protected": TokProtected,
	"private":   TokPrivate,
	"override":  TokOverride,
	"virtual":   TokVirtual,
	"final":     TokFinal,
	"operator":  TokOperator,
	"where":     TokWhere,
	"go":        TokGo,
	"chan":      TokChan,
	"select":    TokSelect,
	"reflect":   TokReflect,
	"nameof":    TokNameof,
	"impl":      TokImpl,
	"init":      TokInit,
}

var kindNames = map[Kind]string{
	TokEOF:              "eof",
	TokIdent:            "identifier",
	TokInt:              "integer",
	TokFloat:            "float",
	TokChar:             "char literal",
	TokString:           "string literal",
	TokTemplateRaw:      "backtick literal",
	TokModule:           "module",
	TokImport:           "import",
	TokAs:               "as",
	TokFrom:             "from",
	TokExport:           "export",
	TokExtern:           "extern",
	TokStruct:           "struct",
	TokClass:            "class",
	TokInterface:        "interface",
	TokEnum:             "enum",
	TokType:             "type",
	TokConst:            "const",
	TokAuto:             "auto",
	TokVoid:             "void",
	TokBool:             "bool",
	TokI8:               "i8",
	TokI16:              "i16",
	TokI32:              "i32",
	TokI64:              "i64",
	TokI128:             "i128",
	TokU8:               "u8",
	TokU16:              "u16",
	TokU32:              "u32",
	TokU64:              "u64",
	TokU128:             "u128",
	TokByte:             "byte",
	TokCharType:         "char",
	TokF64:              "f64",
	TokDecimal:          "decimal",
	TokStringType:       "string",
	TokBufferType:       "buffer",
	TokIntType:          "int",
	TokUintType:         "uint",
	TokArray:            "array",
	TokVector:           "vector",
	TokMap:              "map",
	TokSet:              "set",
	TokOptional:         "optional",
	TokUnknown:          "unknown",
	TokErrorType:        "error",
	TokNil:              "nil",
	TokTrue:             "true",
	TokFalse:            "false",
	TokIf:               "if",
	TokElse:             "else",
	TokWhile:            "while",
	TokDo:               "do",
	TokFor:              "for",
	TokSwitch:           "switch",
	TokCase:             "case",
	TokDefault:          "default",
	TokBreak:            "break",
	TokContinue:         "continue",
	TokOut:              "out",
	TokReturn:           "return",
	TokDefer:            "defer",
	TokTry:              "try",
	TokCatch:            "catch",
	TokFinally:          "finally",
	TokThrow:            "throw",
	TokThis:             "this",
	TokSuper:            "super",
	TokStatic:           "static",
	TokPublic:           "public",
	TokProtected:        "protected",
	TokPrivate:          "private",
	TokOverride:         "override",
	TokVirtual:          "virtual",
	TokFinal:            "final",
	TokOperator:         "operator",
	TokWhere:            "where",
	TokGo:               "go",
	TokChan:             "chan",
	TokSelect:           "select",
	TokReflect:          "reflect",
	TokNameof:           "nameof",
	TokImpl:             "impl",
	TokInit:             "init",
	TokLParen:           "(",
	TokRParen:           ")",
	TokLBrace:           "{",
	TokRBrace:           "}",
	TokLBracket:         "[",
	TokRBracket:         "]",
	TokSemicolon:        ";",
	TokComma:            ",",
	TokDot:              ".",
	TokDotDot:           "..",
	TokDotDotEq:         "..=",
	TokEllipsis:         "...",
	TokColon:            ":",
	TokColonColon:       "::",
	TokColonEq:          ":=",
	TokQuestion:         "?",
	TokQuestionDot:      "?.",
	TokQuestionQuestion: "??",
	TokArrow:            "->",
	TokRecv:             "<-",
	TokAt:               "@",
	TokAssign:           "=",
	TokPlus:             "+",
	TokMinus:            "-",
	TokStar:             "*",
	TokSlash:            "/",
	TokPercent:          "%",
	TokAmp:              "&",
	TokPipe:             "|",
	TokCaret:            "^",
	TokTilde:            "~",
	TokBang:             "!",
	TokShl:              "<<",
	TokShr:              ">>",
	TokEqEq:             "==",
	TokNotEq:            "!=",
	TokLt:               "<",
	TokLe:               "<=",
	TokGt:               ">",
	TokGe:               ">=",
	TokAndAnd:           "&&",
	TokOrOr:             "||",
	TokPlusEq:           "+=",
	TokMinusEq:          "-=",
	TokStarEq:           "*=",
	TokSlashEq:          "/=",
	TokPercentEq:        "%=",
	TokAmpEq:            "&=",
	TokPipeEq:           "|=",
	TokCaretEq:          "^=",
	TokShlEq:            "<<=",
	TokShrEq:            ">>=",
	TokPlusPlus:         "++",
	TokMinusMinus:       "--",
	TokStarDot:          ".*",
}

// KindName returns a human-readable token description.
func KindName(k Kind) string {
	if s, ok := kindNames[k]; ok {
		return s
	}
	return xm.StringCat("token(", xm.I(int(k)), ")")
}

// Token is one lexical token.
type Token struct {
	Kind   Kind
	Lit    string // raw text or literal lexeme
	Str    string // decoded string/template contents
	IntVal uint64
	Radix  int
	Suffix string
	Float  float64
	Char   rune
	Pos    ast.Pos
}

func (t Token) Text() string {
	if t.Kind == TokIdent || t.Kind == TokString || t.Kind == TokChar || t.Kind == TokTemplateRaw || t.Kind == TokInt || t.Kind == TokFloat {
		return t.Lit
	}
	if s, ok := kindNames[t.Kind]; ok {
		return s
	}
	return t.Lit
}

// IsTypeKeyword reports whether k is a built-in type keyword.
func IsTypeKeyword(k Kind) bool {
	switch k {
	case TokVoid, TokBool, TokI8, TokI16, TokI32, TokI64, TokI128, TokU8, TokU16, TokU32, TokU64, TokU128,
		TokByte, TokCharType, TokF64, TokDecimal, TokStringType, TokBufferType, TokChan,
		TokArray, TokVector, TokMap, TokSet, TokOptional, TokUnknown, TokErrorType:
		return true
	}
	return false
}

// Lexer scans xmcpp source into tokens.
type Lexer struct {
	file string
	src  string
	pos  int
	line int
	col  int
	Diag *diag.List
}

// New creates a Lexer.
func New(file, src string, list *diag.List) *Lexer {
	if list == nil {
		list = &diag.List{}
	}
	return &Lexer{file: file, src: src, line: 1, col: 1, Diag: list}
}

func (l *Lexer) here(n int) ast.Pos {
	return ast.Pos{File: l.file, Line: l.line, Col: l.col, Offset: l.pos, Len: n}
}

func (l *Lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) peekAt(n int) byte {
	if l.pos+n >= len(l.src) {
		return 0
	}
	return l.src[l.pos+n]
}

func (l *Lexer) advance() byte {
	c := l.src[l.pos]
	l.pos++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *Lexer) skipTrivia() {
	for l.pos < len(l.src) {
		c := l.peek()
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			l.advance()
			continue
		}
		if c == '/' && l.peekAt(1) == '/' {
			for l.pos < len(l.src) && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if c == '/' && l.peekAt(1) == '*' {
			startLine, startCol := l.line, l.col
			l.advance()
			l.advance()
			closed := false
			for l.pos < len(l.src) {
				if l.peek() == '*' && l.peekAt(1) == '/' {
					l.advance()
					l.advance()
					closed = true
					break
				}
				l.advance()
			}
			if !closed {
				l.Diag.Error(l.file, startLine, startCol, "unterminated block comment")
			}
			continue
		}
		break
	}
}

// Next returns the next token.
func (l *Lexer) Next() Token {
	l.skipTrivia()
	start := l.here(1)
	if l.pos >= len(l.src) {
		start.Len = 0
		return Token{Kind: TokEOF, Pos: start}
	}
	c := l.peek()
	// Identifier or keyword.
	if isIdentStartByte(c) {
		return l.scanIdent()
	}
	if c >= '0' && c <= '9' {
		return l.scanNumber()
	}
	switch c {
	case '(':
		l.advance()
		return Token{Kind: TokLParen, Lit: "(", Pos: start}
	case ')':
		l.advance()
		return Token{Kind: TokRParen, Lit: ")", Pos: start}
	case '{':
		l.advance()
		return Token{Kind: TokLBrace, Lit: "{", Pos: start}
	case '}':
		l.advance()
		return Token{Kind: TokRBrace, Lit: "}", Pos: start}
	case '[':
		l.advance()
		return Token{Kind: TokLBracket, Lit: "[", Pos: start}
	case ']':
		l.advance()
		return Token{Kind: TokRBracket, Lit: "]", Pos: start}
	case ';':
		l.advance()
		return Token{Kind: TokSemicolon, Lit: ";", Pos: start}
	case ',':
		l.advance()
		return Token{Kind: TokComma, Lit: ",", Pos: start}
	case '@':
		l.advance()
		return Token{Kind: TokAt, Lit: "@", Pos: start}
	case '~':
		l.advance()
		return Token{Kind: TokTilde, Lit: "~", Pos: start}
	case '"':
		return l.scanString()
	case '\'':
		return l.scanChar()
	case '`':
		return l.scanBacktick()
	}
	return l.scanPunct()
}

func isIdentStartByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPartByte(c byte) bool {
	return isIdentStartByte(c) || (c >= '0' && c <= '9')
}

func (l *Lexer) scanIdent() Token {
	start := l.here(1)
	var b strings.Builder
	for l.pos < len(l.src) && isIdentPartByte(l.peek()) {
		b.WriteByte(l.advance())
	}
	lit := b.String()
	start.Len = len(lit)
	if kw, ok := keywords[lit]; ok {
		return Token{Kind: kw, Lit: lit, Pos: start}
	}
	return Token{Kind: TokIdent, Lit: lit, Pos: start}
}

func (l *Lexer) scanNumber() Token {
	start := l.here(1)
	var raw strings.Builder
	base := 10
	// Radix prefix.
	if l.peek() == '0' {
		n := l.peekAt(1)
		if n == 'x' || n == 'X' || n == 'b' || n == 'B' || n == 'o' || n == 'O' {
			raw.WriteByte(l.advance())
			prefix := l.advance()
			raw.WriteByte(prefix)
			switch prefix {
			case 'x', 'X':
				base = 16
			case 'b', 'B':
				base = 2
			case 'o', 'O':
				base = 8
			}
			digits := 0
			for l.pos < len(l.src) {
				c := l.peek()
				if c == '_' {
					raw.WriteByte(l.advance())
					continue
				}
				if isDigitInBase(c, base) {
					raw.WriteByte(l.advance())
					digits++
					continue
				}
				break
			}
			if digits == 0 {
				l.Diag.Errorf(l.file, start.Line, start.Col, "invalid integer literal %q", raw.String())
			}
			l.scanIntSuffix(&raw)
			return l.finishInt(start, raw.String(), base)
		}
	}
	// Decimal integer/float.
	for l.pos < len(l.src) {
		c := l.peek()
		if c == '_' {
			raw.WriteByte(l.advance())
			continue
		}
		if c >= '0' && c <= '9' {
			raw.WriteByte(l.advance())
			continue
		}
		break
	}
	isFloat := false
	// Fractional part: only treat '.' as decimal point when followed by a digit,
	// so `0..10` remains integer, `..`, integer.
	if l.peek() == '.' && l.peekAt(1) >= '0' && l.peekAt(1) <= '9' {
		isFloat = true
		raw.WriteByte(l.advance())
		for l.pos < len(l.src) {
			c := l.peek()
			if c == '_' {
				raw.WriteByte(l.advance())
				continue
			}
			if c >= '0' && c <= '9' {
				raw.WriteByte(l.advance())
				continue
			}
			break
		}
	}
	// Exponent.
	if l.peek() == 'e' || l.peek() == 'E' {
		next := l.peekAt(1)
		if (next >= '0' && next <= '9') || ((next == '+' || next == '-') && l.peekAt(2) >= '0' && l.peekAt(2) <= '9') {
			isFloat = true
			raw.WriteByte(l.advance())
			if l.peek() == '+' || l.peek() == '-' {
				raw.WriteByte(l.advance())
			}
			for l.pos < len(l.src) && ((l.peek() >= '0' && l.peek() <= '9') || l.peek() == '_') {
				raw.WriteByte(l.advance())
			}
		}
	}
	if isFloat {
		lit := raw.String()
		clean := strings.ReplaceAll(lit, "_", "")
		f, err := strconv.ParseFloat(clean, 64)
		if err != nil {
			l.Diag.Errorf(l.file, start.Line, start.Col, "invalid float literal %q", lit)
		}
		start.Len = len(lit)
		return Token{Kind: TokFloat, Lit: lit, Float: f, Radix: 10, Pos: start}
	}
	suffix := l.scanIntSuffix(&raw)
	_ = suffix
	return l.finishInt(start, raw.String(), base)
}

func isDigitInBase(c byte, base int) bool {
	switch base {
	case 2:
		return c == '0' || c == '1'
	case 8:
		return c >= '0' && c <= '7'
	case 16:
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
	default:
		return c >= '0' && c <= '9'
	}
}

var intSuffixes = []string{"i128", "u128", "i64", "u64", "i32", "u32", "i16", "u16", "i8", "u8", "u", "i"}

func (l *Lexer) scanIntSuffix(raw *strings.Builder) string {
	// Longest suffix match at current position.
	rest := l.src[l.pos:]
	for _, suf := range intSuffixes {
		if strings.HasPrefix(rest, suf) {
			// Avoid consuming the start of an identifier such as `42items`.
			after := byte(0)
			if len(rest) > len(suf) {
				after = rest[len(suf)]
			}
			if after == 0 || !isIdentPartByte(after) {
				for i := 0; i < len(suf); i++ {
					raw.WriteByte(l.advance())
				}
				return suf
			}
		}
	}
	return ""
}

func (l *Lexer) finishInt(start ast.Pos, lit string, base int) Token {
	// Split suffix from digits.
	suffix := ""
	for _, suf := range intSuffixes {
		if strings.HasSuffix(lit, suf) {
			// Only if not part of hex digits: hex can end in i? no hex digits a-f, suffix chars i/u avoid.
			suffix = suf
			lit = lit[:len(lit)-len(suf)]
			break
		}
	}
	digits := lit
	if base != 10 && len(digits) >= 2 && digits[0] == '0' {
		digits = digits[2:]
	}
	clean := strings.ReplaceAll(digits, "_", "")
	if clean == "" {
		l.Diag.Errorf(l.file, start.Line, start.Col, "invalid integer literal %q", lit+suffix)
	}
	u, err := strconv.ParseUint(clean, base, 64)
	if err != nil {
		l.Diag.Errorf(l.file, start.Line, start.Col, "integer literal out of range: %q", lit+suffix)
	}
	start.Len = len(lit) + len(suffix)
	return Token{Kind: TokInt, Lit: lit + suffix, IntVal: u, Radix: base, Suffix: suffix, Pos: start}
}

func (l *Lexer) scanString() Token {
	start := l.here(1)
	l.advance() // opening "
	var val strings.Builder
	for l.pos < len(l.src) {
		c := l.peek()
		if c == '"' {
			l.advance()
			start.Len = l.pos - start.Offset
			return Token{Kind: TokString, Lit: val.String(), Str: val.String(), Pos: start}
		}
		if c == '\n' {
			l.Diag.Error(l.file, start.Line, start.Col, "unterminated string literal")
			start.Len = l.pos - start.Offset
			return Token{Kind: TokString, Lit: val.String(), Str: val.String(), Pos: start}
		}
		if c == '\\' {
			l.advance()
			r, ok := l.scanEscape(start)
			if ok {
				val.WriteRune(r)
			}
			continue
		}
		// Copy UTF-8 byte(s).
		r, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if r == utf8.RuneError && size == 1 {
			l.Diag.Error(l.file, l.line, l.col, "invalid UTF-8 in string literal")
		}
		for i := 0; i < size; i++ {
			val.WriteByte(l.advance())
		}
	}
	l.Diag.Error(l.file, start.Line, start.Col, "unterminated string literal")
	start.Len = l.pos - start.Offset
	return Token{Kind: TokString, Lit: val.String(), Str: val.String(), Pos: start}
}

func (l *Lexer) scanEscape(start ast.Pos) (rune, bool) {
	var c byte
	if l.pos >= len(l.src) {
		return 0, false
	}
	c = l.advance()
	switch c {
	case 'n':
		return '\n', true
	case 't':
		return '\t', true
	case 'r':
		return '\r', true
	case '\\':
		return '\\', true
	case '\'':
		return '\'', true
	case '"':
		return '"', true
	case '`':
		return '`', true
	case '$':
		return '$', true
	case '0':
		return 0, true
	case 'x':
		if l.pos+2 <= len(l.src) {
			hex := l.src[l.pos : l.pos+2]
			if v, err := strconv.ParseUint(hex, 16, 32); err == nil {
				l.advance()
				l.advance()
				return rune(v), true
			}
		}
		l.Diag.Errorf(l.file, start.Line, start.Col, "invalid \\x escape")
		return 0, false
	case 'u':
		if l.peek() == '{' {
			l.advance()
			startPos := l.pos
			for l.pos < len(l.src) && l.peek() != '}' {
				l.advance()
			}
			if l.peek() != '}' {
				l.Diag.Errorf(l.file, start.Line, start.Col, "unterminated \\u{...} escape")
				return 0, false
			}
			hex := l.src[startPos:l.pos]
			l.advance()
			v, err := strconv.ParseUint(hex, 16, 32)
			if err != nil || !utf8.ValidRune(rune(v)) {
				l.Diag.Errorf(l.file, start.Line, start.Col, "invalid unicode escape \\u{%s}", hex)
				return 0, false
			}
			return rune(v), true
		}
		l.Diag.Errorf(l.file, start.Line, start.Col, "expected { after \\u")
		return 0, false
	default:
		l.Diag.Errorf(l.file, start.Line, start.Col, "unknown escape sequence \\%c", c)
		return rune(c), true
	}
}

func (l *Lexer) scanChar() Token {
	start := l.here(1)
	l.advance() // opening '
	var r rune
	count := 0
	for l.pos < len(l.src) {
		c := l.peek()
		if c == '\'' {
			l.advance()
			if count != 1 {
				l.Diag.Error(l.file, start.Line, start.Col, "character literal must contain exactly one character")
			}
			start.Len = l.pos - start.Offset
			return Token{Kind: TokChar, Lit: string(r), Char: r, Pos: start}
		}
		if c == '\n' {
			l.Diag.Error(l.file, start.Line, start.Col, "unterminated character literal")
			break
		}
		if c == '\\' {
			l.advance()
			er, ok := l.scanEscape(start)
			if ok {
				r = er
				count++
			}
			continue
		}
		rr, size := utf8.DecodeRuneInString(l.src[l.pos:])
		for i := 0; i < size; i++ {
			l.advance()
		}
		r = rr
		count++
	}
	l.Diag.Error(l.file, start.Line, start.Col, "unterminated character literal")
	start.Len = l.pos - start.Offset
	return Token{Kind: TokChar, Char: r, Pos: start}
}

// scanBacktick captures the raw backtick literal (template string or field tag).
// Escaped backtick \` is kept with its backslash so template/tag processing can
// decode it uniformly.
func (l *Lexer) scanBacktick() Token {
	start := l.here(1)
	l.advance() // `
	var raw strings.Builder
	for l.pos < len(l.src) {
		c := l.peek()
		if c == '`' {
			l.advance()
			start.Len = l.pos - start.Offset
			return Token{Kind: TokTemplateRaw, Lit: raw.String(), Str: raw.String(), Pos: start}
		}
		if c == '\\' && l.peekAt(1) == '`' {
			l.advance()
			l.advance()
			raw.WriteString("`")
			continue
		}
		if c == '\\' && l.peekAt(1) == '$' {
			l.advance()
			l.advance()
			raw.WriteString("\\$")
			continue
		}
		raw.WriteByte(l.advance())
	}
	l.Diag.Error(l.file, start.Line, start.Col, "unterminated backtick literal")
	start.Len = l.pos - start.Offset
	return Token{Kind: TokTemplateRaw, Lit: raw.String(), Str: raw.String(), Pos: start}
}

func (l *Lexer) scanPunct() Token {
	start := l.here(1)
	// Try three-character punctuators.
	three := ""
	if l.pos+3 <= len(l.src) {
		three = l.src[l.pos : l.pos+3]
	}
	switch three {
	case "..=":
		l.advance()
		l.advance()
		l.advance()
		return Token{Kind: TokDotDotEq, Lit: three, Pos: start}
	case "...":
		l.advance()
		l.advance()
		l.advance()
		return Token{Kind: TokEllipsis, Lit: three, Pos: start}
	case "<<=":
		l.advance()
		l.advance()
		l.advance()
		return Token{Kind: TokShlEq, Lit: three, Pos: start}
	case ">>=":
		l.advance()
		l.advance()
		l.advance()
		return Token{Kind: TokShrEq, Lit: three, Pos: start}
	}
	two := ""
	if l.pos+2 <= len(l.src) {
		two = l.src[l.pos : l.pos+2]
	}
	twoKinds := map[string]Kind{
		"::": TokColonColon,
		":=": TokColonEq,
		"?.": TokQuestionDot,
		"??": TokQuestionQuestion,
		"->": TokArrow,
		"<-": TokRecv,
		"..": TokDotDot,
		".*": TokStarDot,
		"==": TokEqEq,
		"!=": TokNotEq,
		"<=": TokLe,
		">=": TokGe,
		"&&": TokAndAnd,
		"||": TokOrOr,
		"++": TokPlusPlus,
		"--": TokMinusMinus,
		"+=": TokPlusEq,
		"-=": TokMinusEq,
		"*=": TokStarEq,
		"/=": TokSlashEq,
		"%=": TokPercentEq,
		"&=": TokAmpEq,
		"|=": TokPipeEq,
		"^=": TokCaretEq,
		"<<": TokShl,
		">>": TokShr,
	}
	if k, ok := twoKinds[two]; ok {
		l.advance()
		l.advance()
		return Token{Kind: k, Lit: two, Pos: start}
	}
	c := l.advance()
	switch c {
	case '.':
		return Token{Kind: TokDot, Lit: ".", Pos: start}
	case ':':
		return Token{Kind: TokColon, Lit: ":", Pos: start}
	case '?':
		return Token{Kind: TokQuestion, Lit: "?", Pos: start}
	case '=':
		return Token{Kind: TokAssign, Lit: "=", Pos: start}
	case '+':
		return Token{Kind: TokPlus, Lit: "+", Pos: start}
	case '-':
		return Token{Kind: TokMinus, Lit: "-", Pos: start}
	case '*':
		return Token{Kind: TokStar, Lit: "*", Pos: start}
	case '/':
		return Token{Kind: TokSlash, Lit: "/", Pos: start}
	case '%':
		return Token{Kind: TokPercent, Lit: "%", Pos: start}
	case '&':
		return Token{Kind: TokAmp, Lit: "&", Pos: start}
	case '|':
		return Token{Kind: TokPipe, Lit: "|", Pos: start}
	case '^':
		return Token{Kind: TokCaret, Lit: "^", Pos: start}
	case '!':
		return Token{Kind: TokBang, Lit: "!", Pos: start}
	case '<':
		return Token{Kind: TokLt, Lit: "<", Pos: start}
	case '>':
		return Token{Kind: TokGt, Lit: ">", Pos: start}
	}
	l.Diag.Errorf(l.file, start.Line, start.Col, "unexpected character %q", string(c))
	return Token{Kind: TokIdent, Lit: string(c), Pos: start}
}

// Lex tokenizes the entire source.
func Lex(file, src string, list *diag.List) []Token {
	l := New(file, src, list)
	var out []Token
	for {
		t := l.Next()
		out = append(out, t)
		if t.Kind == TokEOF {
			return out
		}
	}
}
