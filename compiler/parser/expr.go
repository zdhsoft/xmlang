package parser

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/lexer"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// parseExpr parses an expression including assignment level operators.
func (p *Parser) parseExpr() ast.Expr {
	return p.parseAssign()
}

// parseAssignInit parses the initializer of a variable declaration. In
// addition to ordinary expressions it accepts a brace initialization list
// without an explicit type, e.g. `vector<i32> v = {1, 2, 3};` or
// `array<i32, 4> a = {1, 2, 3, 4};`.
func (p *Parser) parseAssignInit() ast.Expr {
	if p.at(lexer.TokLBrace) {
		return p.parseInitList(nil)
	}
	return p.parseExpr()
}

func (p *Parser) parseAssign() ast.Expr {
	left := p.parseTernary()
	k := p.tok().Kind
	switch k {
	case lexer.TokAssign, lexer.TokPlusEq, lexer.TokMinusEq, lexer.TokStarEq, lexer.TokSlashEq,
		lexer.TokPercentEq, lexer.TokAmpEq, lexer.TokPipeEq, lexer.TokCaretEq, lexer.TokShlEq, lexer.TokShrEq:
		opTok := p.tok()
		p.pos++
		right := p.parseAssign()
		return &ast.AssignExpr{Op: opTokLit(opTok), L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func opTokLit(t lexer.Token) string {
	if t.Kind == lexer.TokAssign {
		return "="
	}
	return t.Lit
}

func (p *Parser) parseTernary() ast.Expr {
	cond := p.parseNullCoalesce()
	if p.eat(lexer.TokQuestion) {
		then := p.parseExpr()
		p.expect(lexer.TokColon)
		els := p.parseTernary()
		return &ast.TernaryExpr{Cond: cond, Then: then, Else: els,
			Base: ast.Base{Range: ast.Span{Start: cond.Span().Start, End: els.Span().End}}}
	}
	return cond
}

func (p *Parser) parseNullCoalesce() ast.Expr {
	left := p.parseOr()
	if p.eat(lexer.TokQuestionQuestion) {
		right := p.parseNullCoalesce()
		return &ast.BinaryExpr{Op: "??", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseOr() ast.Expr {
	left := p.parseAnd()
	for p.at(lexer.TokOrOr) {
		p.pos++
		right := p.parseAnd()
		left = &ast.BinaryExpr{Op: "||", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseAnd() ast.Expr {
	left := p.parseBitOr()
	for p.at(lexer.TokAndAnd) {
		p.pos++
		right := p.parseBitOr()
		left = &ast.BinaryExpr{Op: "&&", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseBitOr() ast.Expr {
	left := p.parseBitXor()
	for p.at(lexer.TokPipe) {
		p.pos++
		right := p.parseBitXor()
		left = &ast.BinaryExpr{Op: "|", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseBitXor() ast.Expr {
	left := p.parseBitAnd()
	for p.at(lexer.TokCaret) {
		p.pos++
		right := p.parseBitAnd()
		left = &ast.BinaryExpr{Op: "^", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseBitAnd() ast.Expr {
	left := p.parseEquality()
	for p.at(lexer.TokAmp) {
		p.pos++
		right := p.parseEquality()
		left = &ast.BinaryExpr{Op: "&", L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseEquality() ast.Expr {
	left := p.parseComparison()
	for p.at(lexer.TokEqEq) || p.at(lexer.TokNotEq) {
		op := p.tok().Lit
		p.pos++
		right := p.parseComparison()
		left = &ast.BinaryExpr{Op: op, L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseComparison() ast.Expr {
	left := p.parseRange()
	for p.at(lexer.TokLt) || p.at(lexer.TokLe) || p.at(lexer.TokGt) || p.at(lexer.TokGe) {
		op := p.tok().Lit
		p.pos++
		right := p.parseRange()
		left = &ast.BinaryExpr{Op: op, L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseRange() ast.Expr {
	left := p.parseShift()
	if p.at(lexer.TokDotDot) || p.at(lexer.TokDotDotEq) {
		inclusive := p.at(lexer.TokDotDotEq)
		p.pos++
		right := p.parseShift()
		return &ast.RangeExpr{Start: left, End: right, Inclusive: inclusive,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseShift() ast.Expr {
	left := p.parseAdd()
	for p.at(lexer.TokShl) || p.at(lexer.TokShr) {
		op := p.tok().Lit
		p.pos++
		right := p.parseAdd()
		left = &ast.BinaryExpr{Op: op, L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseAdd() ast.Expr {
	left := p.parseMul()
	for p.at(lexer.TokPlus) || p.at(lexer.TokMinus) {
		op := p.tok().Lit
		p.pos++
		right := p.parseMul()
		left = &ast.BinaryExpr{Op: op, L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseMul() ast.Expr {
	left := p.parseUnary()
	for p.at(lexer.TokStar) || p.at(lexer.TokSlash) || p.at(lexer.TokPercent) {
		op := p.tok().Lit
		p.pos++
		right := p.parseUnary()
		left = &ast.BinaryExpr{Op: op, L: left, R: right,
			Base: ast.Base{Range: ast.Span{Start: left.Span().Start, End: right.Span().End}}}
	}
	return left
}

func (p *Parser) parseUnary() ast.Expr {
	t := p.tok()
	switch t.Kind {
	case lexer.TokBang, lexer.TokMinus, lexer.TokPlus, lexer.TokStar, lexer.TokAmp, lexer.TokTilde:
		p.pos++
		x := p.parseUnary()
		return &ast.UnaryExpr{Op: t.Lit, X: x,
			Base: ast.Base{Range: ast.Span{Start: t.Pos, End: x.Span().End}}}
	case lexer.TokPlusPlus, lexer.TokMinusMinus:
		p.pos++
		x := p.parseUnary()
		return &ast.UpdateExpr{Op: t.Lit, X: x, Postfix: false,
			Base: ast.Base{Range: ast.Span{Start: t.Pos, End: x.Span().End}}}
	case lexer.TokAwait:
		p.pos++
		x := p.parseUnary()
		return &ast.AwaitExpr{X: x, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: x.Span().End}}}
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() ast.Expr {
	x := p.parsePrimary()
	for {
		switch p.tok().Kind {
		case lexer.TokLBracket:
			p.pos++
			idx := p.parseExpr()
			end := p.expect(lexer.TokRBracket)
			x = &ast.IndexExpr{X: x, Index: idx, Base: ast.Base{Range: ast.Span{Start: x.Span().Start, End: end.Pos}}}
		case lexer.TokDot, lexer.TokQuestionDot, lexer.TokArrow:
			t := p.tok()
			p.pos++
			name := p.memberName()
			me := &ast.MemberExpr{X: x, Name: name, Optional: t.Kind == lexer.TokQuestionDot, Arrow: t.Kind == lexer.TokArrow}
			if p.at(lexer.TokLt) && p.typeArgStart() {
				me.TypeArgs, _ = p.parseTypeArgs()
			}
			me.Range = ast.Span{Start: x.Span().Start, End: p.tok().Pos}
			x = me
		case lexer.TokStarDot:
			p.pos++
			ref := p.parsePostfix()
			x = &ast.MemberRefExpr{X: x, Ref: ref, Base: ast.Base{Range: ast.Span{Start: x.Span().Start, End: ref.Span().End}}}
		case lexer.TokLParen:
			x = p.finishCall(x, nil)
		case lexer.TokLBrace:
			// Brace construction / init list following a type-like callee, e.g. Point{1, 2}.
			// Only treat as init-list call when callee is an identifier/type expression,
			// not an arbitrary expression such as `if (x) { ... }`.
			if !p.canBraceConstruct(x) {
				return x
			}
			il := p.parseInitList(nil)
			il.Type = exprToTypeRef(x)
			if il.Type != nil {
				x = &ast.CallExpr{Fun: x, Init: il, Base: ast.Base{Range: ast.Span{Start: x.Span().Start, End: il.Span().End}}}
				continue
			}
			return x
		case lexer.TokPlusPlus, lexer.TokMinusMinus:
			t := p.tok()
			p.pos++
			x = &ast.UpdateExpr{Op: t.Lit, X: x, Postfix: true, Base: ast.Base{Range: ast.Span{Start: x.Span().Start, End: t.Pos}}}
		case lexer.TokColonColon:
			// Module/type qualified identifier in expression: `Color::Red`, `m::add`.
			p.pos++
			name := p.memberName()
			me := &ast.MemberExpr{X: x, Name: name, Scope: true}
			if p.at(lexer.TokLt) && p.typeArgStart() {
				me.TypeArgs, _ = p.parseTypeArgs()
			}
			me.Range = ast.Span{Start: x.Span().Start, End: p.tok().Pos}
			x = me
		default:
			return x
		}
	}
}

// memberName accepts identifiers and keywords usable as member names
// (e.g. `obj.type`, `map.set`, `x.` followed by contextual word).
func (p *Parser) memberName() string {
	t := p.tok()
	if t.Kind == lexer.TokIdent || isMemberWord(t.Kind) {
		p.pos++
		return t.Lit
	}
	p.errorf(t.Pos.Line, t.Pos.Col, "expected member name after '.', got %s", p.describe(t))
	// Avoid infinite loops.
	if t.Kind != lexer.TokEOF {
		p.pos++
	}
	return ""
}

func isMemberWord(k lexer.Kind) bool {
	// Many type keywords can be valid method names in stdlib (e.g. `type`, `map`).
	switch k {
	case lexer.TokType, lexer.TokMap, lexer.TokSet, lexer.TokStringType, lexer.TokBool,
		lexer.TokErrorType, lexer.TokPromise, lexer.TokArray, lexer.TokVector, lexer.TokOptional, lexer.TokUnknown,
		lexer.TokStruct, lexer.TokClass, lexer.TokInterface, lexer.TokEnum, lexer.TokDefault, lexer.TokFrom,
		lexer.TokAs, lexer.TokCatch:
		return true
	}
	return false
}

func (p *Parser) canBraceConstruct(x ast.Expr) bool {
	switch n := x.(type) {
	case *ast.Ident:
		// Require the identifier to start uppercase or be a built-in type-like name?
		// xmcpp syntax allows `Type{...}` for both structs and vectors. Lowercase
		// identifiers are unlikely to be used as types except built-ins; if the
		// identifier is a known type keyword it was parsed as TypeExprNode already.
		if len(n.Name) > 0 && n.Name[0] >= 'a' && n.Name[0] <= 'z' {
			// Could still be an alias or lowercase struct; check that the initializer
			// is not a statement block: we only construct when inside an expression
			// context, which callers handle by checking `at(Init)`.
			return false
		}
		return true
	case *ast.TypeExprNode:
		return true
	case *ast.MemberExpr:
		return true
	}
	return false
}

func exprToTypeRef(x ast.Expr) *ast.TypeRef {
	switch n := x.(type) {
	case *ast.Ident:
		return &ast.TypeRef{Kind: ast.TypeNamed, Name: n.Name, Args: n.TypeArgs, Base: ast.Base{Range: n.Span()}}
	case *ast.TypeExprNode:
		return n.Type
	case *ast.MemberExpr:
		if inner := exprToTypeRef(n.X); inner != nil {
			return &ast.TypeRef{Kind: ast.TypeNamed, Name: inner.Name + "." + n.Name, Args: n.TypeArgs, Base: ast.Base{Range: n.Span()}}
		}
	}
	return nil
}

func (p *Parser) finishCall(fun ast.Expr, typeArgs []*ast.TypeRef) ast.Expr {
	start := p.expect(lexer.TokLParen)
	call := &ast.CallExpr{Fun: fun, TypeArgs: typeArgs}
	for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
		arg := ast.CallArg{}
		if p.eat(lexer.TokEllipsis) {
			arg.Spread = true
		}
		arg.Value = p.parseExpr()
		arg.Span = spanTo(start, arg.Value.Span().End)
		call.Args = append(call.Args, arg)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	end := p.expect(lexer.TokRParen)
	call.Range = ast.Span{Start: fun.Span().Start, End: end.Pos}
	return call
}

func (p *Parser) parsePrimary() ast.Expr {
	t := p.tok()
	switch t.Kind {
	case lexer.TokInt:
		p.pos++
		return parseIntLiteral(t)
	case lexer.TokFloat:
		p.pos++
		clean := strings.ReplaceAll(t.Lit, "_", "")
		return &ast.FloatLit{Raw: t.Lit, Value: clean,
			Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokTrue:
		p.pos++
		return &ast.BoolLit{Value: true, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokFalse:
		p.pos++
		return &ast.BoolLit{Value: false, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokChar:
		p.pos++
		return &ast.CharLit{Raw: t.Lit, Value: t.Char, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokString:
		p.pos++
		return &ast.StringLit{Raw: t.Lit, Value: t.Str, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokTemplateRaw:
		p.pos++
		return p.parseTemplate(t)
	case lexer.TokNil:
		p.pos++
		return &ast.NilLit{Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokLParen:
		p.pos++
		x := p.parseExpr()
		end := p.expect(lexer.TokRParen)
		return &ast.GroupExpr{X: x, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: end.Pos}}}
	case lexer.TokLBracket:
		// Lambda? No, `[` at expression start is only used in lambda `[capture](...)`
		// or tuple/list literal; detect lambda by scanning to `](`.
		if p.looksLikeLambda() {
			return p.parseLambda()
		}
		// Multi-value literal `[a, b]` used mainly in return; allow elsewhere as InitList.
		p.pos++
		il := &ast.InitListExpr{}
		start := t
		for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
			e := ast.InitElem{}
			if p.eat(lexer.TokEllipsis) {
				e.Spread = true
			}
			e.Value = p.parseExpr()
			il.Elems = append(il.Elems, e)
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		end := p.expect(lexer.TokRBracket)
		il.Range = spanTo(start, end.Pos)
		return il
	case lexer.TokNameof:
		p.pos++
		p.expect(lexer.TokLParen)
		x := p.parseExpr()
		p.expect(lexer.TokRParen)
		return &ast.NameOfExpr{X: x, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: p.tok().Pos}}}
	case lexer.TokReflect:
		p.pos++
		p.expect(lexer.TokLParen)
		re := &ast.ReflectExpr{}
		// reflect(Type) where Type is a type name, possibly generic.
		save := p.pos
		if p.looksLikeReflectType() {
			tr := p.parseTypeRef()
			re.Type = tr
			re.IsType = true
		} else {
			p.pos = save
			re.X = p.parseExpr()
		}
		p.expect(lexer.TokRParen)
		re.Range = ast.Span{Start: t.Pos, End: p.tok().Pos}
		return re
	case lexer.TokOut, lexer.TokDefault, lexer.TokFrom:
		p.pos++
		return &ast.Ident{Name: t.Lit, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokIntType, lexer.TokUintType:
		p.pos++
		return &ast.Ident{Name: t.Lit, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokIdent:
		// Generic function call: `f<T>(...)`, type construction `Box<i32>{...}`, or
		// comparison `a < b`.
		if p.peek(1).Kind == lexer.TokLt && p.typeArgStartAt(p.pos+1) && p.identWithTypeArgs() {
			p.pos++
			args, _ := p.parseTypeArgs()
			id := &ast.Ident{Name: t.Lit, TypeArgs: args, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: p.tok().Pos}}}
			if p.at(lexer.TokLParen) {
				return p.finishCall(id, args)
			}
			if p.at(lexer.TokLBrace) {
				il := p.parseInitList(nil)
				il.Type = exprToTypeRef(id)
				return &ast.CallExpr{Fun: id, Init: il, TypeArgs: args, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: il.Span().End}}}
			}
			return id
		}
		p.pos++
		return &ast.Ident{Name: t.Lit, Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokThis:
		p.pos++
		return &ast.Ident{Name: "this", Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokSuper:
		p.pos++
		return &ast.Ident{Name: "super", Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokVoid, lexer.TokBool, lexer.TokI8, lexer.TokI16, lexer.TokI32, lexer.TokI64, lexer.TokI128,
		lexer.TokU8, lexer.TokU16, lexer.TokU32, lexer.TokU64, lexer.TokU128, lexer.TokByte, lexer.TokCharType,
		lexer.TokF64, lexer.TokDecimal, lexer.TokStringType,
		lexer.TokArray, lexer.TokVector, lexer.TokMap, lexer.TokSet, lexer.TokOptional, lexer.TokUnknown,
		lexer.TokErrorType, lexer.TokPromise:
		return p.parseTypeExpr()
	case lexer.TokAsync:
		// async lambda
		return p.parseAsyncLambda()
	}
	p.errorf(t.Pos.Line, t.Pos.Col, "unexpected %s in expression", p.describe(t))
	// Error recovery: consume the token so callers make progress.
	if t.Kind != lexer.TokEOF {
		p.pos++
	}
	return &ast.BadExpr{Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
}

// parseTypeExpr parses a built-in type used in expression position:
// `i32(x)`, `vector<i32>{...}`, `Promise<i32>.resolve(1)`.
func (p *Parser) parseTypeExpr() ast.Expr {
	start := p.tok()
	tr := p.parseTypeRef()
	te := &ast.TypeExprNode{Type: tr, Base: ast.Base{Range: ast.Span{Start: start.Pos, End: p.tok().Pos}}}
	return te
}

func isConstLikeName(lit string) bool {
	hasUnderscore := false
	for i := 0; i < len(lit); i++ {
		ch := lit[i]
		if ch == '_' {
			hasUnderscore = true
			continue
		}
		if ch >= 'a' && ch <= 'z' {
			return false
		}
	}
	return hasUnderscore
}

func (p *Parser) looksLikeReflectType() bool {
	// A type is a built-in type keyword, a single identifier followed by ')'
	// or '<...>' ')', or a qualified name such as `std.Foo`. A lowercase
	// identifier followed by ')' is ambiguous: `reflect(x)` is reflection on
	// a value, while `reflect(Type)` is reflection on a type. The checker
	// accepts the value form and resolves identifiers that name a type.
	if p.at(lexer.TokIdent) {
		next := p.peek(1).Kind
		if next == lexer.TokRParen {
			// Uppercase initial that is not a CONST_CASE name (all-caps with
			// underscores) or a known constant declared in this file is treated
			// as a type reference. All-caps names such as MAX_SIZE are values.
			lit := p.tok().Lit
			if len(lit) == 0 || lit[0] < 'A' || lit[0] > 'Z' {
				return false
			}
			if isConstLikeName(lit) {
				return false
			}
			return true
		}
		if next == lexer.TokLt {
			return true
		}
		if next == lexer.TokDot || next == lexer.TokColonColon {
			return true
		}
		return false
	}
	return lexer.IsTypeKeyword(p.tok().Kind)
}

// identWithTypeArgs checks whether `name<...>` closes right before `(` or `{`
// or member access, to avoid mistaking `a < b` for generic instantiation.
func (p *Parser) identWithTypeArgs() bool {
	if p.peek(1).Kind != lexer.TokLt {
		return false
	}
	i := p.pos + 1
	depth := 0
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokShr {
			depth -= 2
		} else if k == lexer.TokLt {
			depth++
		} else if k == lexer.TokGt {
			depth--
		} else if k == lexer.TokSemicolon || k == lexer.TokRBrace || k == lexer.TokAssign {
			return false
		}
		if depth <= 0 {
			if i+1 < len(p.toks) {
				next := p.toks[i+1].Kind
				return xm.IsIn(next, lexer.TokLParen, lexer.TokLBrace, lexer.TokDot, lexer.TokColonColon, lexer.TokQuestionDot)
			}
			return false
		}
		i++
	}
	return false
}

func (p *Parser) looksLikeLambda() bool {
	// `[` capture `]` `(` ...
	i := p.pos + 1
	depth := 1
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokLBracket {
			depth++
		} else if k == lexer.TokRBracket {
			depth--
			if depth == 0 {
				return i+1 < len(p.toks) && (p.toks[i+1].Kind == lexer.TokLParen || p.toks[i+1].Kind == lexer.TokLBrace)
			}
		} else if k == lexer.TokSemicolon || k == lexer.TokEOF {
			return false
		}
		i++
	}
	return false
}

func (p *Parser) parseLambda() *ast.LambdaExpr {
	start := p.expect(lexer.TokLBracket)
	lam := &ast.LambdaExpr{}
	// Capture list.
	for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
		if p.at(lexer.TokAmp) {
			p.pos++
			if p.at(lexer.TokRBracket) || p.at(lexer.TokComma) {
				lam.Captures = append(lam.Captures, ast.Capture{AllRef: true})
			} else {
				nt := p.expect(lexer.TokIdent)
				lam.Captures = append(lam.Captures, ast.Capture{Name: nt.Lit, ByRef: true})
			}
		} else if p.at(lexer.TokAssign) {
			p.pos++
			if p.at(lexer.TokLBracket) {
				continue
			}
			lam.Captures = append(lam.Captures, ast.Capture{AllValue: true})
		} else if p.at(lexer.TokThis) {
			p.pos++
			lam.Captures = append(lam.Captures, ast.Capture{Name: "this", This: true})
		} else if p.at(lexer.TokIdent) {
			nt := p.tok()
			p.pos++
			lam.Captures = append(lam.Captures, ast.Capture{Name: nt.Lit})
		} else {
			t := p.tok()
			p.errorf(t.Pos.Line, t.Pos.Col, "expected capture in lambda")
			p.pos++
		}
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokRBracket)
	p.parseLambdaParams(lam)
	if p.eat(lexer.TokArrow) {
		lam.ReturnType = p.parseTypeRef()
	}
	if p.at(lexer.TokLBrace) {
		lam.Body = p.parseBlock()
	} else {
		// Single expression body `[x] x + 1`? Not in spec; require block.
		t := p.tok()
		p.errorf(t.Pos.Line, t.Pos.Col, "expected lambda body '{ ... }'")
	}
	lam.Range = ast.Span{Start: start.Pos, End: p.tok().Pos}
	return lam
}

func (p *Parser) parseAsyncLambda() *ast.LambdaExpr {
	start := p.expect(lexer.TokAsync)
	lam := p.parseLambda()
	lam.Async = true
	lam.Range = ast.Span{Start: start.Pos, End: lam.Range.End}
	return lam
}

func (p *Parser) parseLambdaParams(lam *ast.LambdaExpr) {
	p.expect(lexer.TokLParen)
	for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
		ps := p.tok()
		param := ast.Param{}
		if p.eat(lexer.TokEllipsis) {
			param.Variadic = true
			nt := p.expect(lexer.TokIdent)
			param.Name = nt.Lit
			param.Range = spanTo(ps, nt.Pos)
		} else {
			// Either `(x)` untyped or `(int x)` typed.
			if p.at(lexer.TokIdent) && (p.peek(1).Kind == lexer.TokComma || p.peek(1).Kind == lexer.TokRParen || p.peek(1).Kind == lexer.TokAssign) {
				nt := p.tok()
				param.Name = nt.Lit
				p.pos++
				param.Range = spanTo(ps, nt.Pos)
			} else {
				param.Type = p.parseTypeRef()
				nt := p.expect(lexer.TokIdent)
				param.Name = nt.Lit
				param.Range = spanTo(ps, nt.Pos)
			}
		}
		lam.Params = append(lam.Params, param)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokRParen)
}

// parseTemplate converts a backtick token into a TemplateExpr by scanning `${...}`
// interpolation segments and lexing/parsing each expression with position info.
func (p *Parser) parseTemplate(t lexer.Token) ast.Expr {
	raw := t.Str
	te := &ast.TemplateExpr{}
	var lit strings.Builder
	baseLine := t.Pos.Line
	baseCol := t.Pos.Col
	line, col := t.Pos.Line, t.Pos.Col+1 // after opening backtick
	flushLit := func() {
		if lit.Len() > 0 {
			te.Parts = append(te.Parts, &ast.StringLit{Value: lit.String(), Raw: lit.String(),
				Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}})
			lit.Reset()
		}
	}
	i := 0
	for i < len(raw) {
		c := raw[i]
		if c == '\n' {
			lit.WriteByte(c)
			line++
			col = 1
			i++
			continue
		}
		if c == '\\' && i+1 < len(raw) {
			next := raw[i+1]
			if next == '$' {
				// escaped ${
				lit.WriteByte('$')
				i += 2
				col += 2
				continue
			}
			// Decode other escapes directly.
			switch next {
			case 'n':
				lit.WriteByte('\n')
				i += 2
			case 't':
				lit.WriteByte('\t')
				i += 2
			case 'r':
				lit.WriteByte('\r')
				i += 2
			case '\\':
				lit.WriteByte('\\')
				i += 2
			case '`':
				lit.WriteByte('`')
				i += 2
			case '"':
				lit.WriteByte('"')
				i += 2
			default:
				lit.WriteByte('\\')
				lit.WriteByte(next)
				i += 2
			}
			col += 2
			continue
		}
		if c == '$' && i+1 < len(raw) && raw[i+1] == '{' {
			flushLit()
			startLine, startCol := line, col
			// Find matching `}` while respecting strings and nested braces.
			j := i + 2
			depth := 1
			inStr := byte(0)
			esc := false
			for j < len(raw) && depth > 0 {
				ch := raw[j]
				if inStr != 0 {
					if esc {
						esc = false
					} else if ch == '\\' {
						esc = true
					} else if ch == inStr {
						inStr = 0
					}
					j++
					continue
				}
				switch ch {
				case '"', '\'':
					inStr = ch
				case '{':
					depth++
				case '}':
					depth--
				}
				j++
			}
			exprStart := i + 2
			exprEnd := j - 1
			if depth != 0 {
				exprEnd = j
				p.errorf(startLine, startCol, "unterminated ${...} in template string")
			}
			exprText := raw[exprStart:exprEnd]
			// Compute offset of exprText inside token relative to raw, then absolute pos.
			exprOffset := t.Pos.Offset + 2 + exprStart // +1 for opening backtick, +1 for `{`
			subToks := lexTemplateSnippet(p.file, exprText, p.Diag, startLine, startCol, exprOffset)
			sub := New(p.file, subToks, p.Diag)
			sub.pos = 0
			e := sub.parseExpr()
			te.Parts = append(te.Parts, e)
			i = j
			// Advance line/col over consumed interpolation.
			seg := raw[exprStart-2 : j]
			for s := 0; s < len(seg); s++ {
				if seg[s] == '\n' {
					line++
					col = 1
				} else {
					col++
				}
			}
			continue
		}
		// Copy UTF-8 chunk.
		lit.WriteByte(c)
		col++
		i++
	}
	flushLit()
	te.Range = ast.Span{Start: t.Pos, End: ast.Pos{File: t.Pos.File, Line: line, Col: col, Offset: t.Pos.Offset + len(raw) + 2}}
	_ = baseLine
	_ = baseCol
	if len(te.Parts) == 0 {
		return &ast.StringLit{Value: "", Base: ast.Base{Range: te.Range}}
	}
	return te
}

// lexTemplateSnippet lexes template interpolation text with a synthetic
// starting position so diagnostics point into the original file.
func lexTemplateSnippet(file, src string, list *diag.List, line, col, offset int) []lexer.Token {
	// The lexer starts at line 1 col 1; prepend newlines/spaces would distort
	// positions. Instead lex then offset every token's Pos.
	lx := lexer.New(file, src, list)
	var out []lexer.Token
	for {
		t := lx.Next()
		t.Pos.Line += line - 1
		if t.Pos.Line == line {
			t.Pos.Col += col + 1
		}
		t.Pos.Offset += offset
		out = append(out, t)
		if t.Kind == lexer.TokEOF {
			return out
		}
	}
}
