package parser

import (
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/lexer"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// parseBlock parses `{ statements }`.
func (p *Parser) parseBlock() *ast.BlockStmt {
	start := p.expect(lexer.TokLBrace)
	b := &ast.BlockStmt{}
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		stmt := p.parseStmt()
		if stmt != nil {
			b.Stmts = append(b.Stmts, stmt)
		}
	}
	end := p.expect(lexer.TokRBrace)
	b.Range = spanTo(start, end.Pos)
	return b
}

// parseBlockOrStmt parses `{ ... }` or a single statement.
func (p *Parser) parseBlockOrStmt() ast.Stmt {
	if p.at(lexer.TokLBrace) {
		return p.parseBlock()
	}
	return p.parseStmt()
}

func (p *Parser) parseStmt() ast.Stmt {
	decorators := p.parseDecorators()
	t := p.tok()
	switch t.Kind {
	case lexer.TokSemicolon:
		p.pos++
		return &ast.EmptyStmt{Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
	case lexer.TokLBrace:
		if p.looksLikeObjectAssignDestructure() {
			return p.parseDestructure(true)
		}
		return p.parseBlock()
	case lexer.TokIf:
		return p.parseIf()
	case lexer.TokWhile:
		return p.parseWhile()
	case lexer.TokDo:
		return p.parseDoWhile()
	case lexer.TokFor:
		return p.parseFor()
	case lexer.TokSwitch:
		return p.parseSwitch()
	case lexer.TokBreak:
		p.pos++
		st := &ast.BreakStmt{}
		if p.at(lexer.TokIdent) {
			st.Label = p.tok().Lit
			p.pos++
		}
		p.expect(lexer.TokSemicolon)
		st.Range = spanTo(t, p.tok().Pos)
		return st
	case lexer.TokContinue:
		p.pos++
		p.expect(lexer.TokSemicolon)
		return &ast.ContinueStmt{Base: ast.Base{Range: spanTo(t, t.Pos)}}
	case lexer.TokOut:
		if p.peek(1).Kind == lexer.TokSemicolon || (p.peek(1).Kind == lexer.TokIdent && p.peek(2).Kind == lexer.TokSemicolon) {
			p.pos++
			st := &ast.OutStmt{}
			if p.at(lexer.TokIdent) {
				st.Label = p.tok().Lit
				p.pos++
			}
			p.expect(lexer.TokSemicolon)
			st.Range = spanTo(t, t.Pos)
			return st
		}
		// `out` used as an ordinary identifier expression (e.g. `out.write(...)`).
	case lexer.TokReturn:
		return p.parseReturn()
	case lexer.TokDefer:
		p.pos++
		st := &ast.DeferStmt{}
		st.X = p.parseExpr()
		p.expect(lexer.TokSemicolon)
		st.Range = spanTo(t, t.Pos)
		return st
	case lexer.TokThrow:
		p.pos++
		st := &ast.ThrowStmt{}
		if !p.at(lexer.TokSemicolon) {
			st.X = p.parseExpr()
		}
		p.expect(lexer.TokSemicolon)
		st.Range = spanTo(t, t.Pos)
		return st
	case lexer.TokTry:
		return p.parseTry()
	case lexer.TokGo:
		p.pos++
		st := &ast.GoStmt{}
		st.Call = p.parseExpr()
		p.expect(lexer.TokSemicolon)
		st.Range = spanTo(t, t.Pos)
		return st
	case lexer.TokSelect:
		return p.parseSelect()
	case lexer.TokConst:
		if p.peek(1).Kind == lexer.TokLBracket && p.looksLikeDestructureFrom(p.pos+1) {
			return p.parseDestructure(false)
		}
		if p.peek(1).Kind == lexer.TokLBrace && p.looksLikeObjectDestructureFrom(p.pos+1) {
			return p.parseDestructure(false)
		}
		vd := p.parseLocalVarDecl(decorators, true)
		return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
	case lexer.TokAuto:
		return p.parseAutoStmt(decorators)
	case lexer.TokLBracket:
		if p.looksLikePositionalAssignDestructure() {
			return p.parseDestructure(true)
		}
		if p.looksLikePositionalTypedDestructure() {
			return p.parseTypedDestructure()
		}
	case lexer.TokType:
		ta := p.parseTypeAliasDecl(false, decorators)
		return &ast.DeclStmt{Base: ast.Base{Range: ta.Range}, Decl: ta}
	case lexer.TokStruct, lexer.TokClass, lexer.TokInterface, lexer.TokEnum:
		var d ast.Decl
		switch t.Kind {
		case lexer.TokStruct, lexer.TokClass, lexer.TokInterface:
			d = p.parseClassDecl(t.Kind, false, decorators)
		default:
			d = p.parseEnumDecl(false, decorators)
		}
		return &ast.DeclStmt{Base: ast.Base{Range: d.Span()}, Decl: d}
	case lexer.TokIdent:
		// Label: `outer: { ... }`.
		if p.peek(1).Kind == lexer.TokColon {
			p.pos += 2
			stmt := p.parseStmt()
			ls := &ast.LabeledStmt{Label: t.Lit, Stmt: stmt}
			ls.Range = spanTo(t, t.Pos)
			if blk, ok := stmt.(*ast.BlockStmt); ok {
				blk.Label = t.Lit
			}
			return ls
		}
		// Short variable declaration `name := expr;` is not supported.
		if p.peek(1).Kind == lexer.TokColonEq {
			eq := p.peek(1)
			p.errorf(eq.Pos.Line, eq.Pos.Col, "':=' is not supported; use 'auto %s = ...'", t.Lit)
			p.pos += 2
			init := p.parseExpr()
			p.expect(lexer.TokSemicolon)
			vd := &ast.VarDecl{Name: t.Lit, Auto: true, Init: init, Base: ast.Base{Range: spanTo(t, t.Pos)}, Decorators: decorators}
			if vd.Init != nil {
				vd.Range.End = vd.Init.Span().End
			}
			return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
		}
		if p.looksLikeTypedLocalDecl() {
			vd := p.parseLocalVarDecl(decorators, false)
			return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
		}
	case lexer.TokRecv:
		if p.looksLikeTypedLocalDecl() {
			vd := p.parseLocalVarDecl(decorators, false)
			return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
		}
	}
	if lexer.IsTypeKeyword(t.Kind) {
		if p.looksLikeTypedLocalDecl() {
			vd := p.parseLocalVarDecl(decorators, false)
			return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
		}
	}
	// Expression statement or channel send `ch <- v;`.
	start := t
	e := p.parseExpr()
	if p.at(lexer.TokRecv) {
		p.pos++
		val := p.parseExpr()
		p.expect(lexer.TokSemicolon)
		st := &ast.SendStmt{Chan: e, Value: val}
		st.Range = spanTo(start, val.Span().End)
		return st
	}
	p.expect(lexer.TokSemicolon)
	return &ast.ExprStmt{X: e, Base: ast.Base{Range: spanTo(start, e.Span().End)}}
}

// looksLikeTypedLocalDecl checks for `Type name = ...`, `Type name{...}`,
// `Type name;`, `Type name[10]` etc. while avoiding expressions such as
// `int(x)` or `map["k"]`.
func isReservedExprStart(k lexer.Kind) bool {
	switch k {
	case lexer.TokReturn, lexer.TokIf, lexer.TokElse, lexer.TokWhile, lexer.TokDo, lexer.TokFor,
		lexer.TokSwitch, lexer.TokCase, lexer.TokDefault, lexer.TokBreak, lexer.TokContinue,
		lexer.TokThrow, lexer.TokTry, lexer.TokAuto, lexer.TokConst,
		lexer.TokPublic, lexer.TokPrivate, lexer.TokProtected:
		return true
	}
	return false
}

func (p *Parser) looksLikeTypedLocalDecl() bool {
	i := p.pos
	if i >= len(p.toks) {
		return false
	}
	// First token must be a type-like token.
	k := p.toks[i].Kind
	if !(lexer.IsTypeKeyword(k) || k == lexer.TokIdent || k == lexer.TokRecv) {
		return false
	}
	// A simple `ident :=` is handled before this; `ident(...)` is an expression.
	if k == lexer.TokIdent {
		next := p.toks[i+1].Kind
		if xm.IsIn(next, lexer.TokLParen, lexer.TokAssign, lexer.TokDot, lexer.TokLBracket, lexer.TokPlusPlus, lexer.TokMinusMinus, lexer.TokQuestionDot, lexer.TokArrow) {
			return false
		}
		// `x < y` is comparison unless `<...>` is followed by identifier or `*` then identifier.
		if next == lexer.TokLt {
			if !p.typeArgsThenDecl(i) {
				return false
			}
		}
	} else {
		next := p.toks[i+1].Kind
		if k == lexer.TokRecv && next != lexer.TokChan {
			return false
		}
	}
	// Skip qualified/generic type.
	i = p.skipTypeTokens(i)
	if i >= len(p.toks) {
		return false
	}
	// Optional pointer stars.
	for i < len(p.toks) && p.toks[i].Kind == lexer.TokStar {
		i++
	}
	// Now must see identifier followed by =, ;, {, , or [.
	if i >= len(p.toks) || !isIdentToken(p.toks[i].Kind) {
		return false
	}
	i++
	if i >= len(p.toks) {
		return false
	}
	nk := p.toks[i].Kind
	if nk == lexer.TokAssign || nk == lexer.TokSemicolon {
		return true
	}
	// Distinguish declarations (`Type x { ... }`, `vector<int> v = {..}`)
	// from expressions like `Point{1, 2}.x` or `Foo{1,2}` where a function
	// named like the type is called. A brace declaration is valid only when
	// the identifier is followed by a comma, an assignment, or the type is
	// followed further by a semicolon.
	if nk == lexer.TokComma {
		return true
	}
	if nk == lexer.TokLBrace {
		// Look ahead past the balanced braces: declaration iff followed by ';' or '=' or ','.
		j := i
		depth := 0
		for j < len(p.toks) {
			kk := p.toks[j].Kind
			if kk == lexer.TokLBrace {
				depth++
			} else if kk == lexer.TokRBrace {
				depth--
				if depth == 0 {
					j++
					break
				}
			} else if kk == lexer.TokSemicolon && depth == 0 {
				return false
			}
			j++
		}
		if j < len(p.toks) {
			after := p.toks[j].Kind
			if after == lexer.TokSemicolon || after == lexer.TokAssign || after == lexer.TokComma {
				return true
			}
		}
		return false
	}
	return false
}

// typeArgsThenDecl checks pattern `Ident<...> ident =` etc.
func (p *Parser) typeArgsThenDecl(start int) bool {
	i := start
	if i >= len(p.toks) || p.toks[i].Kind != lexer.TokIdent {
		return false
	}
	i++
	if i >= len(p.toks) || p.toks[i].Kind != lexer.TokLt {
		return false
	}
	depth := 0
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokLt {
			depth++
		} else if k == lexer.TokGt {
			depth--
		} else if k == lexer.TokShr {
			depth -= 2
		} else if k == lexer.TokSemicolon || k == lexer.TokLBrace || k == lexer.TokRBrace {
			return false
		}
		i++
		if depth <= 0 {
			break
		}
	}
	for i < len(p.toks) && (p.toks[i].Kind == lexer.TokStar || p.toks[i].Kind == lexer.TokColonColon) {
		i++
		if i < len(p.toks) && p.toks[i].Kind == lexer.TokIdent {
			i++
		}
	}
	if i >= len(p.toks) || p.toks[i].Kind != lexer.TokIdent {
		return false
	}
	i++
	if i >= len(p.toks) {
		return false
	}
	switch p.toks[i].Kind {
	case lexer.TokAssign, lexer.TokSemicolon, lexer.TokLBrace, lexer.TokComma:
		return true
	}
	return false
}

func (p *Parser) skipTypeTokens(i int) int {
	if i >= len(p.toks) {
		return i
	}
	if i < len(p.toks) && p.toks[i].Kind == lexer.TokRecv {
		i++
	}
	// qualified name
	for i < len(p.toks) && (p.toks[i].Kind == lexer.TokIdent || lexer.IsTypeKeyword(p.toks[i].Kind)) {
		i++
		if i < len(p.toks) && p.toks[i].Kind == lexer.TokRecv {
			i++
		}
		if i < len(p.toks) && (p.toks[i].Kind == lexer.TokDot || p.toks[i].Kind == lexer.TokColonColon) {
			i++
			continue
		}
		break
	}
	if i < len(p.toks) && p.toks[i].Kind == lexer.TokLt {
		depth := 1
		i++
		for i < len(p.toks) && depth > 0 {
			switch p.toks[i].Kind {
			case lexer.TokLt:
				depth++
			case lexer.TokGt:
				depth--
			case lexer.TokShr:
				depth -= 2
			}
			i++
		}
	}
	return i
}

// parseAutoStmt distinguishes destructuring from simple auto declarations.
func (p *Parser) parseAutoStmt(decorators []ast.Decorator) ast.Stmt {
	if p.peek(1).Kind == lexer.TokLBracket && p.looksLikeDestructure() {
		return p.parseDestructure(false)
	}
	if p.peek(1).Kind == lexer.TokLBrace && p.looksLikeObjectDestructure() {
		return p.parseDestructure(false)
	}
	vd := p.parseLocalVarDecl(decorators, false)
	return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
}

func (p *Parser) looksLikeDestructure() bool {
	return p.looksLikeDestructureFrom(p.pos + 1)
}

func (p *Parser) looksLikeDestructureFrom(start int) bool {
	// auto [a, b] = expr; (or const [a, b] = expr; when start points at '[')
	i := start + 1
	depth := 1
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokLBracket {
			depth++
		} else if k == lexer.TokRBracket {
			depth--
			if depth == 0 {
				return i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokAssign
			}
		} else if k == lexer.TokSemicolon || k == lexer.TokLBrace || k == lexer.TokEOF {
			return false
		}
		i++
	}
	return false
}

func (p *Parser) looksLikeObjectDestructure() bool {
	return p.looksLikeObjectDestructureFrom(p.pos + 1)
}

func (p *Parser) looksLikeObjectDestructureFrom(start int) bool {
	i := start + 1
	depth := 1
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokLBrace {
			depth++
		} else if k == lexer.TokRBrace {
			depth--
			if depth == 0 {
				return i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokAssign
			}
		} else if k == lexer.TokSemicolon || k == lexer.TokEOF {
			return false
		}
		i++
	}
	return false
}

// looksLikePositionalAssignDestructure matches `[a, b] = expr;` when every
// pattern element is a simple identifier.
func (p *Parser) looksLikePositionalAssignDestructure() bool {
	start := p.pos
	i := start + 1
	expectName := true
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokRBracket {
			return expectName == false && i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokAssign
		}
		if expectName {
			if k != lexer.TokIdent {
				return false
			}
			expectName = false
		} else {
			if k == lexer.TokComma {
				expectName = true
			} else {
				return false
			}
		}
		i++
	}
	return false
}

// looksLikePositionalTypedDestructure matches `[i32, string] [a, b] = expr;`.
func (p *Parser) looksLikePositionalTypedDestructure() bool {
	i := p.pos + 1
	depth := 1
	for i < len(p.toks) && depth > 0 {
		switch p.toks[i].Kind {
		case lexer.TokLBracket:
			depth++
		case lexer.TokRBracket:
			depth--
		}
		i++
	}
	if depth != 0 || i >= len(p.toks) || p.toks[i].Kind != lexer.TokLBracket {
		return false
	}
	// Reuse the assignment pattern lookahead on the second bracket group.
	saved := p.pos
	p.pos = i
	ok := p.looksLikePositionalAssignDestructure()
	p.pos = saved
	return ok
}

// parseTypedDestructure parses `[T1, T2] [a, b] = expr;`.
func (p *Parser) parseTypedDestructure() *ast.DestructureStmt {
	tr := p.parseTypeRef()
	if tr == nil || tr.Kind != ast.TypeTuple {
		pos := p.tok().Pos
		if tr != nil {
			pos = tr.Span().Start
		}
		p.errorf(pos.Line, pos.Col, "expected tuple type in destructuring")
	}
	return p.parseDestructureTail(false, tr)
}

// looksLikeObjectAssignDestructure matches `{x, y} = expr;` or `{x: a} = expr;`.
func (p *Parser) looksLikeObjectAssignDestructure() bool {
	i := p.pos + 1
	expectName := true
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokRBrace {
			return expectName == false && i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokAssign
		}
		if expectName {
			if k != lexer.TokIdent {
				return false
			}
			expectName = false
			if i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokColon {
				i += 2
				if i >= len(p.toks) || p.toks[i].Kind != lexer.TokIdent {
					return false
				}
			}
			i++
			continue
		}
		if k == lexer.TokComma {
			expectName = true
			i++
			continue
		}
		return false
	}
	return false
}

func (p *Parser) parseDestructure(assign bool) *ast.DestructureStmt {
	return p.parseDestructureTail(assign, nil)
}

func (p *Parser) parseDestructureTail(assign bool, typ *ast.TypeRef) *ast.DestructureStmt {
	start := p.tok()
	ds := &ast.DestructureStmt{Assign: assign, Type: typ}
	if p.eat(lexer.TokAuto) {
		// consume
	} else if p.eat(lexer.TokConst) {
		ds.Const = true
	}
	if p.eat(lexer.TokLBracket) {
		ds.Object = false
		for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
			nt := p.tok()
			if nt.Kind == lexer.TokIdent {
				ds.Names = append(ds.Names, nt.Lit)
				p.pos++
			} else {
				p.errorf(nt.Pos.Line, nt.Pos.Col, "expected variable name in destructuring")
				break
			}
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		p.expect(lexer.TokRBracket)
	} else if p.eat(lexer.TokLBrace) {
		ds.Object = true
		for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
			nt := p.tok()
			if nt.Kind == lexer.TokIdent {
				name := nt.Lit
				field := name
				p.pos++
				if p.eat(lexer.TokColon) {
					// `{field: local}` or `{name}`.
					lt := p.expect(lexer.TokIdent)
					name = lt.Lit
				}
				ds.Names = append(ds.Names, name)
				ds.Fields = append(ds.Fields, field)
			} else {
				p.errorf(nt.Pos.Line, nt.Pos.Col, "expected field name in destructuring")
				break
			}
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		p.expect(lexer.TokRBrace)
	} else {
		p.errorf(start.Pos.Line, start.Pos.Col, "expected '[' or '{' after auto")
	}
	if len(ds.Names) == 0 {
		p.errorf(start.Pos.Line, start.Pos.Col, "destructuring pattern must name at least one variable")
	}
	p.expect(lexer.TokAssign)
	ds.Value = p.parseExpr()
	if re, ok := ds.Value.(*ast.RecvExpr); ok && len(ds.Names) == 2 {
		re.CommaOk = true
	}
	p.expect(lexer.TokSemicolon)
	ds.Range = spanTo(start, ds.Value.Span().End)
	return ds
}

func (p *Parser) parseLocalVarDecl(decorators []ast.Decorator, constDecl bool) *ast.VarDecl {
	start := p.tok()
	static := p.eat(lexer.TokStatic)
	if constDecl {
		p.expect(lexer.TokConst)
	}
	if p.eat(lexer.TokAuto) {
		nt := p.expect(lexer.TokIdent)
		vd := &ast.VarDecl{Name: nt.Lit, Auto: true, Const: constDecl, Static: static, Decorators: decorators}
		if p.eat(lexer.TokColon) {
			vd.Type = p.parseTypeRef()
		}
		if p.eat(lexer.TokAssign) {
			vd.Init = p.parseAssignInit()
		} else if p.at(lexer.TokLBrace) {
			vd.Init = p.parseInitList(nil)
		} else if vd.Type == nil {
			p.errorf(nt.Pos.Line, nt.Pos.Col, "variable %q requires an initializer", nt.Lit)
		}
		p.expect(lexer.TokSemicolon)
		vd.Range = spanTo(start, p.tok().Pos)
		return vd
	}
	typ := p.parseTypeRef()
	for p.eat(lexer.TokStar) {
		typ = &ast.TypeRef{Kind: ast.TypePointer, Elem: typ, Ptr: true, Base: typ.Base}
	}
	nt := p.tok()
	if !isIdentToken(nt.Kind) {
		p.errorf(nt.Pos.Line, nt.Pos.Col, "expected variable name after type")
		p.recoverBlock()
		return &ast.VarDecl{Name: "_", Base: ast.Base{Range: spanTo(start, nt.Pos)}}
	}
	p.pos++
	vd := &ast.VarDecl{Name: nt.Lit, Type: typ, Const: constDecl, Static: static, Decorators: decorators}
	if p.eat(lexer.TokAssign) {
		vd.Init = p.parseAssignInit()
	} else if p.at(lexer.TokLBrace) {
		vd.Init = p.parseInitList(nil)
	}
	// Local array C-style `int a[3]` is not xmcpp syntax; ignore.
	p.expect(lexer.TokSemicolon)
	vd.Range = spanTo(start, nt.Pos)
	return vd
}

func (p *Parser) parseIf() *ast.IfStmt {
	start := p.expect(lexer.TokIf)
	st := &ast.IfStmt{}
	p.expect(lexer.TokLParen)
	// Condition declaration: `if (auto n = expr)` or `if (Type n = expr)`.
	if p.at(lexer.TokAuto) && p.peek(1).Kind == lexer.TokIdent && p.peek(2).Kind == lexer.TokAssign {
		p.pos++
		nt := p.expect(lexer.TokIdent)
		p.expect(lexer.TokAssign)
		init := p.parseExpr()
		vd := &ast.VarDecl{Name: nt.Lit, Auto: true, Init: init, Base: ast.Base{Range: spanTo(start, init.Span().End)}}
		st.Init = vd
		st.Cond = init
	} else if p.looksLikeCondDecl() {
		// Parse typed condition declaration inside the parens by rewinding a synthetic semicolon approach.
		vd := p.parseCondDecl()
		st.Init = vd
		st.Cond = vd.Init
	} else {
		st.Cond = p.parseExpr()
	}
	p.expect(lexer.TokRParen)
	st.Then = p.parseBlockOrStmt()
	if p.eat(lexer.TokElse) {
		st.HasElse = true
		if p.at(lexer.TokIf) {
			st.Else = p.parseIf()
		} else {
			st.Else = p.parseBlockOrStmt()
		}
	}
	st.Range = spanTo(start, st.Then.Span().End)
	if st.Else != nil {
		st.Range.End = st.Else.Span().End
	}
	return st
}

// looksLikeCondDecl checks for `Type name =` inside an if condition.
func (p *Parser) looksLikeCondDecl() bool {
	i := p.pos
	if i >= len(p.toks) {
		return false
	}
	k := p.toks[i].Kind
	if !(lexer.IsTypeKeyword(k) || k == lexer.TokIdent || k == lexer.TokRecv) {
		return false
	}
	if k == lexer.TokIdent && !xm.IsIn(p.toks[i+1].Kind, lexer.TokIdent, lexer.TokLt, lexer.TokStar) {
		return false
	}
	i = p.skipTypeTokens(i)
	for i < len(p.toks) && p.toks[i].Kind == lexer.TokStar {
		i++
	}
	if i+1 < len(p.toks) && p.toks[i].Kind == lexer.TokIdent && p.toks[i+1].Kind == lexer.TokAssign {
		return true
	}
	return false
}

func (p *Parser) parseCondDecl() *ast.VarDecl {
	start := p.tok()
	typ := p.parseTypeRef()
	nt := p.expect(lexer.TokIdent)
	p.expect(lexer.TokAssign)
	init := p.parseExpr()
	return &ast.VarDecl{Name: nt.Lit, Type: typ, Init: init, Auto: typ != nil && typ.Name == "auto", Base: ast.Base{Range: spanTo(start, init.Span().End)}}
}

func (p *Parser) parseWhile() *ast.WhileStmt {
	start := p.expect(lexer.TokWhile)
	st := &ast.WhileStmt{}
	p.expect(lexer.TokLParen)
	st.Cond = p.parseExpr()
	p.expect(lexer.TokRParen)
	st.Body = p.parseBlockOrStmt()
	st.Range = spanTo(start, st.Body.Span().End)
	return st
}

func (p *Parser) parseDoWhile() *ast.DoWhileStmt {
	start := p.expect(lexer.TokDo)
	st := &ast.DoWhileStmt{}
	st.Body = p.parseBlockOrStmt()
	p.expect(lexer.TokWhile)
	p.expect(lexer.TokLParen)
	st.Cond = p.parseExpr()
	p.expect(lexer.TokRParen)
	p.expect(lexer.TokSemicolon)
	st.Range = spanTo(start, st.Cond.Span().End)
	return st
}

func (p *Parser) parseFor() ast.Stmt {
	start := p.expect(lexer.TokFor)
	p.expect(lexer.TokLParen)
	// Range for: `for (auto x : expr)`, `for (Type x : expr)`, `for (auto [k, v] : expr)`.
	if p.looksLikeRangeFor() {
		rf := &ast.RangeForStmt{}
		if p.at(lexer.TokAuto) && p.peek(1).Kind == lexer.TokLBracket {
			p.pos++
			p.expect(lexer.TokLBracket)
			for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
				nt := p.expect(lexer.TokIdent)
				rf.Names = append(rf.Names, nt.Lit)
				if !p.eat(lexer.TokComma) {
					break
				}
			}
			p.expect(lexer.TokRBracket)
		} else {
			var vd *ast.VarDecl
			if p.at(lexer.TokAuto) {
				p.pos++
				nt := p.expect(lexer.TokIdent)
				vd = &ast.VarDecl{Name: nt.Lit, Auto: true}
			} else {
				typ := p.parseTypeRef()
				nt := p.expect(lexer.TokIdent)
				vd = &ast.VarDecl{Name: nt.Lit, Type: typ}
			}
			rf.Decl = vd
		}
		p.expect(lexer.TokColon)
		rf.Iterable = p.parseExpr()
		p.expect(lexer.TokRParen)
		rf.Body = p.parseBlockOrStmt()
		rf.Range = spanTo(start, rf.Body.Span().End)
		return rf
	}
	// Traditional for(init; cond; step).
	st := &ast.ForStmt{}
	if !p.at(lexer.TokSemicolon) {
		st.Init = p.parseForInit()
	}
	p.expect(lexer.TokSemicolon)
	if !p.at(lexer.TokSemicolon) {
		st.Cond = p.parseExpr()
	}
	p.expect(lexer.TokSemicolon)
	if !p.at(lexer.TokRParen) {
		st.Step = p.parseExpr()
	}
	p.expect(lexer.TokRParen)
	st.Body = p.parseBlockOrStmt()
	st.Range = spanTo(start, st.Body.Span().End)
	return st
}

func (p *Parser) looksLikeRangeFor() bool {
	i := p.pos
	for i < len(p.toks) {
		switch p.toks[i].Kind {
		case lexer.TokSemicolon:
			return false
		case lexer.TokColon:
			return true
		case lexer.TokRParen, lexer.TokEOF:
			return false
		}
		i++
	}
	return false
}

func (p *Parser) parseForInit() ast.Stmt {
	t := p.tok()
	// `for (int i = 0; ...)` / `for (auto i = 0; ...)`
	// Short variable declaration `for (i := 0; ...)` is not supported.
	if t.Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokColonEq {
		eq := p.peek(1)
		p.errorf(eq.Pos.Line, eq.Pos.Col, "':=' is not supported; use 'auto %s = ...'", t.Lit)
		p.pos += 2
		init := p.parseExpr()
		vd := &ast.VarDecl{Name: t.Lit, Auto: true, Init: init, Base: ast.Base{Range: spanTo(t, init.Span().End)}}
		return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
	}
	if t.Kind == lexer.TokAuto || lexer.IsTypeKeyword(t.Kind) || t.Kind == lexer.TokIdent {
		save := p.pos
		if t.Kind == lexer.TokAuto {
			p.pos++
			nt := p.tok()
			if nt.Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokAssign {
				p.pos++
				p.pos++
				init := p.parseExpr()
				vd := &ast.VarDecl{Name: nt.Lit, Auto: true, Init: init, Base: ast.Base{Range: spanTo(t, init.Span().End)}}
				return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
			}
			p.pos = save
		} else if p.looksLikeTypedLocalDecl() {
			typ := p.parseTypeRef()
			for p.eat(lexer.TokStar) {
				typ = &ast.TypeRef{Kind: ast.TypePointer, Elem: typ, Ptr: true, Base: typ.Base}
			}
			nt := p.expect(lexer.TokIdent)
			vd := &ast.VarDecl{Name: nt.Lit, Type: typ}
			if p.eat(lexer.TokAssign) {
				vd.Init = p.parseExpr()
			}
			vd.Range = spanTo(t, nt.Pos)
			return &ast.DeclStmt{Base: ast.Base{Range: vd.Base.Range}, Decl: vd}
		}
	}
	e := p.parseExpr()
	return &ast.ExprStmt{X: e, Base: ast.Base{Range: e.Span()}}
}

func (p *Parser) parseSwitch() *ast.SwitchStmt {
	start := p.expect(lexer.TokSwitch)
	st := &ast.SwitchStmt{}
	p.expect(lexer.TokLParen)
	if p.looksLikeCondDecl() {
		st.Init = p.parseCondDecl()
		st.Expr = st.Init.Init
	} else {
		st.Expr = p.parseExpr()
	}
	p.expect(lexer.TokRParen)
	p.expect(lexer.TokLBrace)
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		cl := ast.CaseClause{}
		cstart := p.tok()
		if p.eat(lexer.TokCase) {
			for {
				cl.Exprs = append(cl.Exprs, p.parseExpr())
				if !p.eat(lexer.TokComma) {
					break
				}
			}
			p.expect(lexer.TokColon)
		} else if p.eat(lexer.TokDefault) {
			cl.Default = true
			p.expect(lexer.TokColon)
		} else {
			p.errorf(cstart.Pos.Line, cstart.Pos.Col, "expected 'case' or 'default' in switch")
			p.pos++
			continue
		}
		for !p.at(lexer.TokCase) && !p.at(lexer.TokDefault) && !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
			s := p.parseStmt()
			if s != nil {
				cl.Body = append(cl.Body, s)
			}
		}
		cl.Range = spanTo(cstart, cstart.Pos)
		st.Cases = append(st.Cases, cl)
	}
	end := p.expect(lexer.TokRBrace)
	st.Range = spanTo(start, end.Pos)
	return st
}

func (p *Parser) parseReturn() *ast.ReturnStmt {
	start := p.expect(lexer.TokReturn)
	st := &ast.ReturnStmt{}
	if !p.at(lexer.TokSemicolon) {
		if p.at(lexer.TokLBracket) {
			// Multi-return `[a, b]`.
			p.pos++
			for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
				st.Multi = append(st.Multi, p.parseExpr())
				if !p.eat(lexer.TokComma) {
					break
				}
			}
			p.expect(lexer.TokRBracket)
		} else if p.at(lexer.TokLBrace) {
			// Bare brace initializer as return value: `return {a, b};`.
			st.Value = p.parseInitList(nil)
		} else {
			st.Value = p.parseExpr()
		}
	}
	p.expect(lexer.TokSemicolon)
	st.Range = spanTo(start, p.tok().Pos)
	return st
}

func (p *Parser) parseTry() *ast.TryStmt {
	start := p.expect(lexer.TokTry)
	st := &ast.TryStmt{}
	st.Body = p.parseBlock()
	for p.at(lexer.TokCatch) {
		cstart := p.tok()
		p.pos++
		cc := ast.CatchClause{}
		p.expect(lexer.TokLParen)
		if p.eat(lexer.TokEllipsis) {
			cc.All = true
		} else {
			cc.Type = p.parseTypeRef()
			if p.at(lexer.TokIdent) {
				cc.Name = p.tok().Lit
				p.pos++
			}
		}
		p.expect(lexer.TokRParen)
		cc.Body = p.parseBlock()
		cc.Range = spanTo(cstart, cstart.Pos)
		st.Catches = append(st.Catches, cc)
	}
	if p.eat(lexer.TokFinally) {
		st.Finally = p.parseBlock()
	}
	if len(st.Catches) == 0 && st.Finally == nil {
		p.errorf(start.Pos.Line, start.Pos.Col, "try requires at least one catch or finally")
	}
	st.Range = spanTo(start, p.tok().Pos)
	return st
}

// parseInitList parses `{ elem, ... }`, with optional spread `...v`.
func (p *Parser) parseInitList(typ *ast.TypeRef) *ast.InitListExpr {
	start := p.expect(lexer.TokLBrace)
	il := &ast.InitListExpr{Type: typ}
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		elem := ast.InitElem{}
		if p.eat(lexer.TokEllipsis) {
			elem.Spread = true
		}
		if p.at(lexer.TokLBrace) {
			// Nested brace list, e.g. map literal entries `{{"a", 1}, {"b", 2}}`.
			elem.Value = p.parseInitList(nil)
		} else {
			elem.Value = p.parseExpr()
		}
		il.Elems = append(il.Elems, elem)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	end := p.expect(lexer.TokRBrace)
	il.Range = spanTo(start, end.Pos)
	return il
}

func (p *Parser) parseSelect() *ast.SelectStmt {
	start := p.expect(lexer.TokSelect)
	p.expect(lexer.TokLBrace)
	st := &ast.SelectStmt{}
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		var c ast.SelectCase
		if p.at(lexer.TokDefault) {
			p.pos++
			p.expect(lexer.TokColon)
			c.Default = true
		} else {
			p.expect(lexer.TokCase)
			if p.at(lexer.TokAuto) && p.peek(1).Kind == lexer.TokLBracket {
				p.pos++
				p.expect(lexer.TokLBracket)
				for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
					nt := p.expect(lexer.TokIdent)
					c.Names = append(c.Names, nt.Lit)
					if !p.eat(lexer.TokComma) {
						break
					}
				}
				p.expect(lexer.TokRBracket)
				p.expect(lexer.TokAssign)
				c.Decl = true
				c.CommaOk = len(c.Names) == 2
				recv := p.parseExpr()
				if re, ok := recv.(*ast.RecvExpr); ok {
					re.CommaOk = c.CommaOk
					c.Chan = re.X
				} else {
					c.Chan = recv
				}
			} else if p.at(lexer.TokRecv) {
				recv := p.parseExpr()
				if re, ok := recv.(*ast.RecvExpr); ok {
					c.Chan = re.X
				} else {
					c.Chan = recv
				}
			} else if p.at(lexer.TokAuto) {
				p.pos++
				nt := p.expect(lexer.TokIdent)
				c.Names = append(c.Names, nt.Lit)
				c.Decl = true
				p.expect(lexer.TokAssign)
				recv := p.parseExpr()
				if re, ok := recv.(*ast.RecvExpr); ok {
					c.Chan = re.X
				} else {
					c.Chan = recv
				}
			} else {
				left := p.parseExpr()
				if ae, ok := left.(*ast.AssignExpr); ok && ae.Op == "=" {
					c.Value = ae.L
					recv := ae.R
					if re, ok := recv.(*ast.RecvExpr); ok {
						c.Chan = re.X
					} else {
						c.Chan = recv
					}
				} else if p.at(lexer.TokRecv) {
					p.pos++
					c.Send = true
					c.Chan = left
					c.Value = p.parseExpr()
				} else {
					c.Chan = left
				}
			}
			p.expect(lexer.TokColon)
		}
		for !p.at(lexer.TokCase) && !p.at(lexer.TokDefault) && !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
			c.Body = append(c.Body, p.parseStmt())
		}
		st.Cases = append(st.Cases, c)
	}
	end := p.expect(lexer.TokRBrace)
	st.Range = spanTo(start, end.Pos)
	return st
}

var _ = strings.TrimSpace
var _ = xm.IsIn[string]
