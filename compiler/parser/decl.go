package parser

import (
	"strconv"
	"strings"

	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/lexer"
	"github.com/zdhsoft/xmutilsgo/xm"
)

// ParseFile parses module declarations, imports and declarations.
func (p *Parser) ParseFile() *ast.File {
	f := &ast.File{Path: p.file}
	start := p.tok()
	for !p.at(lexer.TokEOF) {
		switch p.tok().Kind {
		case lexer.TokSemicolon:
			p.pos++
			continue
		case lexer.TokModule:
			if f.Module != "" {
				p.errorf(p.tok().Pos.Line, p.tok().Pos.Col, "duplicate module declaration")
			}
			p.pos++
			name := p.parseModulePath()
			p.expect(lexer.TokSemicolon)
			f.Module = name
			continue
		case lexer.TokImport:
			imp := p.parseImport()
			if imp != nil {
				f.Imports = append(f.Imports, imp)
			}
			continue
		case lexer.TokExport:
			// Could be `export { a, b };` or export on a declaration.
			if p.peek(1).Kind == lexer.TokLBrace {
				ex := p.parseExportList()
				f.Exports = append(f.Exports, ex)
				continue
			}
			p.pos++ // consume 'export'
			decl := p.parseDecl(true)
			if decl != nil {
				f.Decls = append(f.Decls, decl)
			}
			continue
		}
		decl := p.parseDecl(false)
		if decl != nil {
			f.Decls = append(f.Decls, decl)
		}
	}
	_ = start
	if f.Module == "" {
		// Derive module name from file stem.
		name := p.file
		if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
			name = name[i+1:]
		}
		name = strings.TrimSuffix(name, ".xmcpp")
		f.Module = name
	}
	f.Range = ast.Span{Start: start.Pos, End: p.tok().Pos}
	return f
}

func (p *Parser) parseModulePath() string {
	parts := []string{}
	if p.at(lexer.TokIdent) || isPathWord(p.tok().Kind) {
		parts = append(parts, p.tok().Lit)
		p.pos++
	} else if p.at(lexer.TokString) {
		parts = append(parts, p.tok().Lit)
		p.pos++
		return parts[0]
	} else {
		t := p.tok()
		p.errorf(t.Pos.Line, t.Pos.Col, "expected module name")
		return ""
	}
	for p.at(lexer.TokDot) {
		p.pos++
		if p.at(lexer.TokIdent) || isPathWord(p.tok().Kind) {
			parts = append(parts, p.tok().Lit)
			p.pos++
			continue
		}
		t := p.tok()
		p.errorf(t.Pos.Line, t.Pos.Col, "expected identifier after '.' in module path")
		break
	}
	return strings.Join(parts, ".")
}

func isDecoratorWord(k lexer.Kind) bool {
	return k == lexer.TokIdent || (k >= lexer.TokModule && k <= lexer.TokInit)
}

func isPathWord(k lexer.Kind) bool {
	return lexer.IsTypeKeyword(k) || k == lexer.TokNil || k == lexer.TokTrue || k == lexer.TokFalse || k == lexer.TokErrorType
}

func (p *Parser) parseImport() *ast.ImportDecl {
	start := p.expect(lexer.TokImport)
	imp := &ast.ImportDecl{}
	if p.at(lexer.TokLBrace) {
		imp.Selective = true
		p.pos++
		for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
			item := ast.ImportItem{}
			t := p.tok()
			if t.Kind != lexer.TokIdent {
				p.errorf(t.Pos.Line, t.Pos.Col, "expected imported symbol name")
				break
			}
			item.Name = t.Lit
			item.Span = ast.Span{Start: t.Pos}
			p.pos++
			if p.eat(lexer.TokAs) {
				at := p.expect(lexer.TokIdent)
				item.Alias = at.Lit
			}
			imp.Items = append(imp.Items, item)
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		p.expect(lexer.TokRBrace)
		p.expect(lexer.TokFrom)
		imp.Path = p.parseModulePath()
		p.expect(lexer.TokSemicolon)
		imp.Range = spanTo(start, p.tok().Pos)
		return imp
	}
	if p.at(lexer.TokString) {
		imp.Path = p.tok().Lit
		p.pos++
	} else {
		imp.Path = p.parseModulePath()
	}
	if p.eat(lexer.TokAs) {
		at := p.expect(lexer.TokIdent)
		imp.Alias = at.Lit
	}
	p.expect(lexer.TokSemicolon)
	imp.Range = spanTo(start, p.tok().Pos)
	return imp
}

func (p *Parser) parseExportList() *ast.ExportDecl {
	start := p.expect(lexer.TokExport)
	p.expect(lexer.TokLBrace)
	ex := &ast.ExportDecl{}
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		item := ast.ExportItem{}
		t := p.tok()
		if t.Kind == lexer.TokIdent || lexer.IsTypeKeyword(t.Kind) {
			item.Name = t.Lit
			p.pos++
		} else {
			p.errorf(t.Pos.Line, t.Pos.Col, "expected exported symbol name")
			break
		}
		if p.eat(lexer.TokAs) {
			at := p.expect(lexer.TokIdent)
			item.Alias = at.Lit
		}
		ex.Items = append(ex.Items, item)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokRBrace)
	p.expect(lexer.TokSemicolon)
	ex.Range = spanFrom(start, p.tok().Pos)
	return ex
}

// parseDecorators parses zero or more @name(args) decorators.
func (p *Parser) parseDecorators() []ast.Decorator {
	var out []ast.Decorator
	for p.at(lexer.TokAt) {
		start := p.tok()
		p.pos++
		nameTok := p.tok()
		if nameTok.Kind != lexer.TokIdent && !isPathWord(nameTok.Kind) && !isDecoratorWord(nameTok.Kind) {
			p.errorf(nameTok.Pos.Line, nameTok.Pos.Col, "expected decorator name after '@'")
			break
		}
		p.pos++
		dec := ast.Decorator{Name: nameTok.Lit}
		dec.Range = spanFrom(start, nameTok.Pos)
		if p.at(lexer.TokLParen) {
			p.pos++
			for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
				dec.Args = append(dec.Args, p.parseExpr())
				if !p.eat(lexer.TokComma) {
					break
				}
			}
			p.expect(lexer.TokRParen)
		}
		out = append(out, dec)
	}
	return out
}

// parseDecl parses a top-level declaration. exported indicates an `export`
// prefix was consumed by the caller.
func (p *Parser) parseDecl(exported bool) ast.Decl {
	decorators := p.parseDecorators()
	t := p.tok()
	switch t.Kind {
	case lexer.TokStruct, lexer.TokClass, lexer.TokInterface:
		cd := p.parseClassDecl(t.Kind, exported, decorators)
		return cd
	case lexer.TokEnum:
		return p.parseEnumDecl(exported, decorators)
	case lexer.TokType:
		return p.parseTypeAliasDecl(exported, decorators)
	case lexer.TokConst:
		return p.parseVarDecl(exported, true, decorators)
	case lexer.TokStatic:
		return p.parseFuncOrVarDecl(exported, decorators)
	}
	// Function, constructor-like, or variable declaration.
	return p.parseFuncOrVarDecl(exported, decorators)
}

func (p *Parser) parseClassDecl(kind lexer.Kind, exported bool, decorators []ast.Decorator) *ast.ClassDecl {
	start := p.tok()
	p.pos++
	nameTok := p.expect(lexer.TokIdent)
	cd := &ast.ClassDecl{Name: nameTok.Lit, Export: exported, Decorators: decorators}
	switch kind {
	case lexer.TokStruct:
		cd.Kind = "struct"
	case lexer.TokInterface:
		cd.Kind = "interface"
	default:
		cd.Kind = "class"
	}
	if p.at(lexer.TokLt) {
		cd.TypeParams, _ = p.parseTypeParams()
	}
	if p.eat(lexer.TokColon) {
		colon := p.toks[p.pos-1]
		if cd.Kind != "class" {
			p.errorf(colon.Pos.Line, colon.Pos.Col, "%s %q cannot inherit or implement interfaces", cd.Kind, cd.Name)
			for !p.at(lexer.TokLBrace) && !p.at(lexer.TokImpl) && !p.at(lexer.TokWhere) && !p.at(lexer.TokEOF) {
				p.pos++
			}
		} else {
			cd.BaseClass = p.parseTypeRef()
			if p.eat(lexer.TokComma) {
				p.errorf(p.tok().Pos.Line, p.tok().Pos.Col, "class supports single inheritance; list interfaces after impl:")
				for {
					_ = p.parseTypeRef()
					if !p.eat(lexer.TokComma) {
						break
					}
				}
			}
		}
	}
	if p.at(lexer.TokImpl) {
		implTok := p.tok()
		p.pos++
		if cd.Kind != "class" {
			p.errorf(implTok.Pos.Line, implTok.Pos.Col, "%s %q cannot implement interfaces", cd.Kind, cd.Name)
		}
		p.expect(lexer.TokColon)
		for {
			if p.at(lexer.TokLBrace) || p.at(lexer.TokWhere) || p.at(lexer.TokEOF) {
				break
			}
			cd.Interfaces = append(cd.Interfaces, p.parseTypeRef())
			if !p.eat(lexer.TokComma) {
				break
			}
		}
	}
	if p.eat(lexer.TokWhere) {
		cd.Where = p.parseWhereClause()
	}
	p.expect(lexer.TokLBrace)
	access := "public" // struct/interface default public
	if cd.Kind == "class" {
		access = "private"
	}
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		if p.eat(lexer.TokSemicolon) {
			continue
		}
		// Access specifier label: `public:` etc.
		if (p.at(lexer.TokPublic) || p.at(lexer.TokProtected) || p.at(lexer.TokPrivate)) && p.peek(1).Kind == lexer.TokColon {
			if cd.Kind == "struct" {
				p.errorf(p.tok().Pos.Line, p.tok().Pos.Col, "struct %q cannot use access labels", cd.Name)
			}
			access = p.tok().Lit
			if cd.Kind == "struct" {
				access = "public"
			}
			p.pos += 2
			continue
		}
		if p.at(lexer.TokRBrace) {
			break
		}
		if p.at(lexer.TokInit) {
			istart := p.tok()
			if p.peek(1).Kind != lexer.TokLBrace {
				p.errorf(istart.Pos.Line, istart.Pos.Col, "init must be an init block: init { ... }")
				p.pos++
				for !p.at(lexer.TokLBrace) && !p.at(lexer.TokSemicolon) && !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
					p.pos++
				}
				if p.at(lexer.TokLBrace) {
					p.parseBlock()
				} else {
					p.eat(lexer.TokSemicolon)
				}
				continue
			}
			p.pos++
			if cd.Kind == "interface" {
				p.errorf(istart.Pos.Line, istart.Pos.Col, "interface %q cannot declare init blocks", cd.Name)
			}
			body := p.parseBlock()
			ib := &ast.InitBlock{Body: body}
			ib.Range = spanFrom(istart, p.tok().Pos)
			cd.Inits = append(cd.Inits, ib)
			continue
		}
		memberDecs := p.parseDecorators()
		if p.at(lexer.TokStatic) && p.peek(1).Kind != lexer.TokLParen && !p.looksLikeStaticMethod() {
			p.pos++
			cd.StaticFields = append(cd.StaticFields, p.parseFieldDecl(access, memberDecs, true, cd.Kind)...)
			continue
		}
		// Destructor: ~Name()
		if p.at(lexer.TokTilde) {
			dstart := p.tok()
			p.pos++
			dn := p.expect(lexer.TokIdent)
			fd := &ast.FuncDecl{Name: dn.Lit, Receiver: cd.Name, IsDtor: true, DestructorNm: "~" + dn.Lit, Access: access, Decorators: memberDecs, ModName: p.file}
			fd.Range = spanFrom(dstart, dn.Pos)
			p.parseFuncSigRest(fd, cd)
			cd.Destructor = fd
			continue
		}
		// Constructor: Name(...) with no return type.
		if p.at(lexer.TokIdent) && p.peek(1).Kind == lexer.TokLParen && p.tok().Lit == cd.Name {
			cstart := p.tok()
			p.pos++
			fd := &ast.FuncDecl{Name: cd.Name, Receiver: cd.Name, IsCtor: true, Access: access, Decorators: memberDecs, ModName: p.file}
			fd.Range = spanFrom(cstart, cstart.Pos)
			p.parseFuncSigRest(fd, cd)
			cd.Constructors = append(cd.Constructors, fd)
			continue
		}
		// Operator method: ReturnType operator+sym(...)
		// Otherwise attempt field vs method.
		save := p.pos
		if p.looksLikeMethod() {
			fd := p.parseMethodDecl(cd, access, memberDecs)
			if fd != nil {
				cd.Methods = append(cd.Methods, fd)
			}
			continue
		}
		p.pos = save
		fields := p.parseFieldDecl(access, memberDecs, false, cd.Kind)
		cd.Fields = append(cd.Fields, fields...)
	}
	p.expect(lexer.TokRBrace)
	p.eat(lexer.TokSemicolon)
	cd.Range = spanTo(start, p.tok().Pos)
	cd.ModName = p.file
	return cd
}

func (p *Parser) looksLikeStaticMethod() bool {
	saved := p.pos
	if p.at(lexer.TokStatic) {
		p.pos++
	} else if p.peek(1).Kind == lexer.TokStatic {
		p.pos += 2
	} else {
		return false
	}
	// Skip static and delegate to looksLikeMethod.
	ok := p.looksLikeMethod()
	p.pos = saved
	return ok
}

// looksLikeMethod does a lightweight scan to check whether the current member
// starts with `Type name (` (method) rather than a field declaration.
func (p *Parser) looksLikeMethod() bool {
	i := p.pos
	// Skip modifiers.
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == lexer.TokStatic || k == lexer.TokVirtual || k == lexer.TokOverride || k == lexer.TokFinal || k == lexer.TokConst {
			i++
			continue
		}
		break
	}
	// Skip type reference tokens: identifiers/keywords with generics, *, [, ].
	if i >= len(p.toks) {
		return false
	}
	if lexer.IsTypeKeyword(p.toks[i].Kind) || p.toks[i].Kind == lexer.TokIdent {
		i++
	} else {
		return false
	}
	for i < len(p.toks) {
		switch p.toks[i].Kind {
		case lexer.TokLt:
			depth := 1
			i++
			for i < len(p.toks) && depth > 0 {
				if p.toks[i].Kind == lexer.TokLt {
					depth++
				} else if p.toks[i].Kind == lexer.TokGt {
					depth--
				} else if p.toks[i].Kind == lexer.TokShr {
					depth -= 2
				}
				i++
			}
		case lexer.TokDotDot:
			i++
		case lexer.TokStar, lexer.TokLBracket, lexer.TokRBracket, lexer.TokComma:
			i++
			for i < len(p.toks) && p.toks[i].Kind == lexer.TokInt {
				i++
			}
		case lexer.TokIdent:
			// Expect method name then '(' possibly after operator.
			if i+1 < len(p.toks) {
				if p.toks[i+1].Kind == lexer.TokLParen {
					return true
				}
				if p.toks[i+1].Kind == lexer.TokOperator {
					return true
				}
			}
			return false
		case lexer.TokOperator:
			// `ReturnType operator+(...)` / `operator[]( ... )`
			if i+1 < len(p.toks) && p.toks[i+1].Kind == lexer.TokLParen {
				return true
			}
			// 带符号的运算符重载：`operator+`、`operator[]` 等。
			for j := i + 1; j < len(p.toks); j++ {
				k := p.toks[j].Kind
				if k == lexer.TokLParen {
					return true
				}
				if p.toks[j].Pos.Line != p.toks[i].Pos.Line {
					return false
				}
				if k == lexer.TokSemicolon || k == lexer.TokLBrace || k == lexer.TokRBrace || k == lexer.TokAssign {
					return false
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

func (p *Parser) parseFieldDecl(access string, decorators []ast.Decorator, static bool, kind string) []*ast.FieldDecl {
	var out []*ast.FieldDecl
	start := p.tok()
	typ := p.parseTypeRef()
	// C++ allows `int a, b;` in structs/classes.
	for {
		nameTok := p.expect(lexer.TokIdent)
		f := &ast.FieldDecl{Name: nameTok.Lit, Type: typ, Access: access, Static: static, Decorators: decorators}
		f.Range = spanTo(start, nameTok.Pos)
		if p.eat(lexer.TokAssign) {
			f.Init = p.parseExpr()
		}
		if p.at(lexer.TokTemplateRaw) {
			f.Tags = parseTags(p.tok().Lit)
			p.pos++
		}
		out = append(out, f)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokSemicolon)
	_ = kind
	return out
}

func parseTags(raw string) map[string]string {
	tags := map[string]string{}
	i := 0
	for i < len(raw) {
		for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\n' || raw[i] == '\r') {
			i++
		}
		if i >= len(raw) {
			break
		}
		j := i
		for j < len(raw) && raw[j] != ':' && raw[j] != ' ' && raw[j] != '\t' {
			j++
		}
		key := raw[i:j]
		if j >= len(raw) || raw[j] != ':' {
			i = j
			continue
		}
		j++ // skip :
		if j >= len(raw) || raw[j] != '"' {
			i = j
			continue
		}
		j++ // opening quote
		var val strings.Builder
		esc := false
		for j < len(raw) {
			c := raw[j]
			if esc {
				val.WriteByte(c)
				esc = false
				j++
				continue
			}
			if c == '\\' {
				esc = true
				j++
				continue
			}
			if c == '"' {
				j++
				break
			}
			val.WriteByte(c)
			j++
		}
		tags[key] = val.String()
		i = j
	}
	return tags
}

func (p *Parser) parseMethodDecl(cd *ast.ClassDecl, access string, decorators []ast.Decorator) *ast.FuncDecl {
	start := p.tok()
	fd := &ast.FuncDecl{Receiver: cd.Name, Access: access, Decorators: decorators, ModName: p.file}
	fd.Range = spanFrom(start, p.tok().Pos)
	for {
		switch p.tok().Kind {
		case lexer.TokStatic:
			fd.Static = true
			p.pos++
			continue
		case lexer.TokVirtual:
			fd.Virtual = true
			p.pos++
			continue
		case lexer.TokOverride:
			fd.Override = true
			p.pos++
			continue
		case lexer.TokFinal:
			fd.Final = true
			p.pos++
			continue
		}
		break
	}
	// Return type is required unless operator.
	fd.ReturnType = p.parseTypeRef()
	if p.eat(lexer.TokOperator) {
		fd.Operator = p.parseOperatorName()
		fd.Name = "operator" + fd.Operator
	} else {
		nameTok := p.expect(lexer.TokIdent)
		fd.Name = nameTok.Lit
	}
	if p.at(lexer.TokLt) {
		fd.TypeParams, _ = p.parseTypeParams()
	}
	p.parseFuncSigRest(fd, cd)
	return fd
}

func (p *Parser) parseOperatorName() string {
	t := p.tok()
	switch t.Kind {
	case lexer.TokLBracket:
		p.expect(lexer.TokLBracket)
		p.expect(lexer.TokRBracket)
		return "[]"
	case lexer.TokLParen:
		p.expect(lexer.TokLParen)
		p.expect(lexer.TokRParen)
		return "()"
	}
	// Support multi-token operators like <<, ==, +=.
	op := t.Text()
	p.pos++
	if len(op) == 0 {
		p.errorf(t.Pos.Line, t.Pos.Col, "expected operator symbol after 'operator'")
	}
	return op
}

func (p *Parser) parseFuncSigRest(fd *ast.FuncDecl, cd *ast.ClassDecl) {
	if fd.IsCtor || fd.IsDtor {
		fd.ReturnType = nil
	}
	p.expect(lexer.TokLParen)
	for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
		param := ast.Param{}
		pstart := p.tok()
		if p.eat(lexer.TokEllipsis) {
			param.Variadic = true
			nt := p.expect(lexer.TokIdent)
			param.Name = nt.Lit
			param.Range = spanFrom(pstart, nt.Pos)
		} else {
			// `T name` or `Name` in declarations; function pointer types not supported.
			param.Type = p.parseTypeRef()
			nt := p.tok()
			if nt.Kind == lexer.TokIdent {
				param.Name = nt.Lit
				p.pos++
			} else {
				p.errorf(nt.Pos.Line, nt.Pos.Col, "expected parameter name")
			}
			param.Range = spanFrom(pstart, nt.Pos)
		}
		if p.eat(lexer.TokAssign) {
			param.Default = p.parseAssign()
		}
		fd.Params = append(fd.Params, param)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokRParen)
	// Modifiers after parameter list.
	for {
		switch p.tok().Kind {
		case lexer.TokConst:
			fd.ConstMethod = true
			p.pos++
			continue
		case lexer.TokOverride:
			fd.Override = true
			p.pos++
			continue
		case lexer.TokFinal:
			fd.Final = true
			p.pos++
			continue
		case lexer.TokVirtual:
			fd.Virtual = true
			p.pos++
			continue
		}
		break
	}
	if p.eat(lexer.TokWhere) {
		fd.Where = p.parseWhereClause()
	}
	if p.eat(lexer.TokColon) {
		// Initializer list: Base(args), field(args)
		for {
			item := ast.InitItem{}
			nt := p.tok()
			if nt.Kind == lexer.TokIdent || isPathWord(nt.Kind) {
				nt = p.expect(nt.Kind)
			} else {
				p.errorf(nt.Pos.Line, nt.Pos.Col, "expected initializer name")
				break
			}
			item.Name = nt.Lit
			if p.eat(lexer.TokLParen) {
				for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
					item.Args = append(item.Args, p.parseExpr())
					if !p.eat(lexer.TokComma) {
						break
					}
				}
				p.expect(lexer.TokRParen)
			} else if p.at(lexer.TokLBrace) {
				p.pos++
				for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
					item.Args = append(item.Args, p.parseExpr())
					if !p.eat(lexer.TokComma) {
						break
					}
				}
				p.expect(lexer.TokRBrace)
			}
			fd.InitList = append(fd.InitList, item)
			if !p.eat(lexer.TokComma) {
				break
			}
		}
	}
	if p.eat(lexer.TokSemicolon) {
		fd.Forward = true
		return
	}
	fd.Body = p.parseBlock()
}

func (p *Parser) parseTypeParams() ([]ast.TypeParam, ast.Span) {
	start := p.expect(lexer.TokLt)
	var out []ast.TypeParam
	for !p.at(lexer.TokGt) && !p.at(lexer.TokEOF) {
		nt := p.expect(lexer.TokIdent)
		tp := ast.TypeParam{Name: nt.Lit}
		tp.Range = ast.Span{Start: nt.Pos, End: nt.Pos}
		// Optional bound `T: Comparable` (extension accepted).
		if p.eat(lexer.TokColon) {
			for {
				ct := p.tok()
				if ct.Kind == lexer.TokIdent {
					tp.Constraints = append(tp.Constraints, ct.Lit)
					p.pos++
				} else {
					break
				}
				if !p.eat(lexer.TokPlus) {
					break
				}
			}
		}
		out = append(out, tp)
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	p.expect(lexer.TokGt)
	return out, spanFrom(start, start.Pos)
}

func (p *Parser) parseWhereClause() map[string][]string {
	out := map[string][]string{}
	for {
		t := p.tok()
		if t.Kind != lexer.TokIdent {
			p.errorf(t.Pos.Line, t.Pos.Col, "expected type parameter name in where clause")
			break
		}
		name := t.Lit
		p.pos++
		if !p.eat(lexer.TokColon) {
			t2 := p.tok()
			p.errorf(t2.Pos.Line, t2.Pos.Col, "expected ':' after %s in where clause", name)
			break
		}
		var constraints []string
		for {
			ct := p.tok()
			if ct.Kind == lexer.TokIdent {
				constraints = append(constraints, ct.Lit)
				p.pos++
			} else {
				p.errorf(ct.Pos.Line, ct.Pos.Col, "expected constraint name")
				break
			}
			if !p.eat(lexer.TokPlus) {
				break
			}
		}
		out[name] = constraints
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	return out
}

func (p *Parser) parseEnumDecl(exported bool, decorators []ast.Decorator) *ast.EnumDecl {
	start := p.expect(lexer.TokEnum)
	nameTok := p.expect(lexer.TokIdent)
	ed := &ast.EnumDecl{Name: nameTok.Lit, Export: exported, Decorators: decorators}
	if p.eat(lexer.TokColon) {
		ed.Underlying = p.parseTypeRef()
	}
	p.expect(lexer.TokLBrace)
	for !p.at(lexer.TokRBrace) && !p.at(lexer.TokEOF) {
		mt := p.expect(lexer.TokIdent)
		m := ast.EnumMember{Name: mt.Lit}
		m.Range = ast.Span{Start: mt.Pos, End: mt.Pos}
		if p.eat(lexer.TokAssign) {
			m.Value = p.parseExpr()
		}
		ed.Members = append(ed.Members, m)
		if !p.eat(lexer.TokComma) {
			// Semicolon or closing brace after last member.
			break
		}
	}
	p.expect(lexer.TokRBrace)
	p.eat(lexer.TokSemicolon)
	ed.Range = spanFrom(start, nameTok.Pos)
	return ed
}

func (p *Parser) parseTypeAliasDecl(exported bool, decorators []ast.Decorator) *ast.TypeAliasDecl {
	start := p.expect(lexer.TokType)
	nameTok := p.expect(lexer.TokIdent)
	p.expect(lexer.TokAssign)
	target := p.parseTypeRef()
	p.expect(lexer.TokSemicolon)
	ta := &ast.TypeAliasDecl{Name: nameTok.Lit, Target: target, Export: exported, Decorators: decorators}
	ta.Range = spanFrom(start, nameTok.Pos)
	return ta
}

func (p *Parser) parseVarDecl(exported, constDecl bool, decorators []ast.Decorator) *ast.VarDecl {
	start := p.tok()
	static := p.eat(lexer.TokStatic)
	if constDecl {
		p.expect(lexer.TokConst)
	}
	// auto name [: type] = expr;
	if p.eat(lexer.TokAuto) {
		nameTok := p.expect(lexer.TokIdent)
		vd := &ast.VarDecl{Name: nameTok.Lit, Auto: true, Const: constDecl, Export: exported, Static: static, Decorators: decorators}
		if p.eat(lexer.TokColon) {
			vd.Type = p.parseTypeRef()
		}
		if p.eat(lexer.TokAssign) {
			vd.Init = p.parseAssignInit()
		} else if p.at(lexer.TokLBrace) {
			vd.Init = p.parseInitList(nil)
		} else if vd.Type == nil {
			t := p.tok()
			p.errorf(t.Pos.Line, t.Pos.Col, "auto variable %q requires an initializer", nameTok.Lit)
		}
		p.expect(lexer.TokSemicolon)
		vd.Range = spanFrom(start, nameTok.Pos)
		return vd
	}
	typ := p.parseTypeRef()
	nameTok := p.tok()
	if !isIdentToken(nameTok.Kind) {
		p.errorf(nameTok.Pos.Line, nameTok.Pos.Col, "expected variable name")
		p.recoverTop()
		return nil
	}
	p.pos++
	vd := &ast.VarDecl{Name: nameTok.Lit, Type: typ, Const: constDecl, Export: exported, Static: static, Decorators: decorators}
	if p.eat(lexer.TokAssign) {
		vd.Init = p.parseAssignInit()
	} else if p.at(lexer.TokLBrace) {
		vd.Init = p.parseInitList(nil)
	}
	if p.at(lexer.TokTemplateRaw) {
		vd.Tags = parseTags(p.tok().Lit)
		p.pos++
	}
	p.expect(lexer.TokSemicolon)
	vd.Range = spanFrom(start, nameTok.Pos)
	return vd
}

// parseFuncOrVarDecl distinguishes function declarations from globals.
func (p *Parser) parseFuncOrVarDecl(exported bool, decorators []ast.Decorator) ast.Decl {
	start := p.tok()
	mods := ast.FuncDecl{}
	for {
		switch p.tok().Kind {
		case lexer.TokStatic:
			mods.Static = true
			p.pos++
			continue
		case lexer.TokExtern:
			mods.Extern = true
			p.pos++
			continue
		case lexer.TokVirtual:
			mods.Virtual = true
			p.pos++
			continue
		case lexer.TokOverride:
			mods.Override = true
			p.pos++
			continue
		case lexer.TokFinal:
			mods.Final = true
			p.pos++
			continue
		}
		break
	}
	if p.at(lexer.TokConst) {
		// `const int x = ...;` at top level without `export` handled by parseVarDecl.
		return p.parseVarDecl(exported, true, decorators)
	}
	// Out-of-class destructor: `ClassName::~ClassName() { ... }`.
	if p.at(lexer.TokIdent) && p.peek(1).Kind == lexer.TokColonColon && p.peek(2).Kind == lexer.TokTilde && p.peek(3).Kind == lexer.TokIdent && p.peek(4).Kind == lexer.TokLParen {
		clsTok := p.tok()
		dnTok := p.peek(3)
		if clsTok.Lit != dnTok.Lit {
			p.errorf(dnTok.Pos.Line, dnTok.Pos.Col, "destructor name %q does not match class %q", dnTok.Lit, clsTok.Lit)
		}
		p.pos += 3
		p.pos++ // consume destructor identifier after '~'
		fd := &ast.FuncDecl{
			Name:         dnTok.Lit,
			Receiver:     clsTok.Lit,
			IsDtor:       true,
			DestructorNm: "~" + dnTok.Lit,
			Export:       exported,
			Decorators:   decorators,
			Async:        mods.Async,
			Static:       mods.Static,
			Extern:       mods.Extern,
			Virtual:      mods.Virtual,
			Override:     mods.Override,
			Final:        mods.Final,
			ModName:      p.file,
		}
		p.parseFuncSigRest(fd, nil)
		fd.Range = spanFrom(start, p.tok().Pos)
		return fd
	}
	// Out-of-class constructor: `ClassName::ClassName(...) [ : init_list ] { ... }`.
	if p.at(lexer.TokIdent) && p.peek(1).Kind == lexer.TokColonColon && p.peek(2).Kind == lexer.TokIdent && p.tok().Lit == p.peek(2).Lit && p.peek(3).Kind == lexer.TokLParen {
		clsTok := p.tok()
		nameTok := p.peek(2)
		p.pos += 2
		p.pos++ // consume constructor identifier
		fd := &ast.FuncDecl{
			Name:       nameTok.Lit,
			Receiver:   clsTok.Lit,
			IsCtor:     true,
			Export:     exported,
			Decorators: decorators,
			Async:      mods.Async,
			Static:     mods.Static,
			Extern:     mods.Extern,
			Virtual:    mods.Virtual,
			Override:   mods.Override,
			Final:      mods.Final,
			ModName:    p.file,
		}
		p.parseFuncSigRest(fd, nil)
		fd.Range = spanFrom(start, p.tok().Pos)
		return fd
	}
	// Need lookahead to distinguish `Type name(` from `Type name;` / `Type name =`.
	save := p.pos
	// Parse return type (could be multi-return `[T, error]`).
	retType := p.parseTypeRef()
	nameTok := p.tok()
	if nameTok.Kind == lexer.TokOperator {
		// Free operator: `Vec2 operator+(...)`.
		p.pos++
		fd := &ast.FuncDecl{ReturnType: retType, Operator: p.parseOperatorName(), Export: exported, Decorators: decorators, Async: mods.Async, Static: mods.Static, Extern: mods.Extern, ModName: p.file}
		fd.Name = "operator" + fd.Operator
		if p.at(lexer.TokLt) {
			fd.TypeParams, _ = p.parseTypeParams()
		}
		p.parseFuncSigRest(fd, nil)
		fd.Range = spanFrom(start, nameTok.Pos)
		return fd
	}
	// Out-of-class member function or operator:
	// `ReturnType ClassName::method(args...) { ... }` /
	// `ReturnType ClassName::operator+(args...) { ... }`.
	if nameTok.Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokColonColon {
		clsTok := nameTok
		p.pos += 2 // consume class name and '::'
		fd := &ast.FuncDecl{
			Receiver:   clsTok.Lit,
			ReturnType: retType,
			Export:     exported,
			Decorators: decorators,
			Async:      mods.Async,
			Static:     mods.Static,
			Extern:     mods.Extern,
			Virtual:    mods.Virtual,
			Override:   mods.Override,
			Final:      mods.Final,
			ModName:    p.file,
		}
		if p.at(lexer.TokOperator) {
			p.pos++
			fd.Operator = p.parseOperatorName()
			fd.Name = "operator" + fd.Operator
		} else {
			mn := p.expect(lexer.TokIdent)
			fd.Name = mn.Lit
		}
		if p.at(lexer.TokLt) {
			fd.TypeParams, _ = p.parseTypeParams()
		}
		p.parseFuncSigRest(fd, nil)
		fd.Range = spanFrom(start, p.tok().Pos)
		return fd
	}
	if nameTok.Kind != lexer.TokIdent {
		t := p.tok()
		p.errorf(t.Pos.Line, t.Pos.Col, "expected declaration name, got %s", p.describe(t))
		p.recoverTop()
		return nil
	}
	p.pos++
	// Generic type params.
	afterName := p.pos
	if p.at(lexer.TokLt) {
		tp, _ := p.parseTypeParams()
		if p.at(lexer.TokLParen) {
			fd := &ast.FuncDecl{Name: nameTok.Lit, ReturnType: retType, TypeParams: tp, Export: exported, Decorators: decorators, Async: mods.Async, Static: mods.Static, Extern: mods.Extern, ModName: p.file}
			p.parseFuncSigRest(fd, nil)
			fd.Range = spanFrom(start, nameTok.Pos)
			return fd
		}
		// Not a generic function; rewind for variable declaration (comparison etc.).
		p.pos = afterName
	}
	if p.at(lexer.TokLParen) {
		fd := &ast.FuncDecl{Name: nameTok.Lit, ReturnType: retType, Export: exported, Decorators: decorators, Async: mods.Async, Static: mods.Static, Extern: mods.Extern, ModName: p.file}
		p.parseFuncSigRest(fd, nil)
		// Forward declaration `void log(...args);` is allowed.
		fd.Forward = fd.Body == nil
		fd.Range = spanFrom(start, nameTok.Pos)
		return fd
	}
	// It is a variable with explicit type.
	p.pos = save
	vd := p.parseVarDecl(exported, false, decorators)
	_ = vd
	return vd
}

// parseTypeRef parses a type expression.
func (p *Parser) parseTypeRef() *ast.TypeRef {
	start := p.tok()
	tr := &ast.TypeRef{}
	tr.Range = ast.Span{Start: start.Pos, End: start.Pos}
	switch start.Kind {
	case lexer.TokLParen:
		// Function type `(T) -> U` or parenthesized type.
		p.pos++
		var params []*ast.TypeRef
		for !p.at(lexer.TokRParen) && !p.at(lexer.TokEOF) {
			params = append(params, p.parseTypeRef())
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		p.expect(lexer.TokRParen)
		if p.eat(lexer.TokArrow) {
			tr.Kind = ast.TypeFunc
			tr.ParamTypes = params
			tr.Result = p.parseTypeRef()
			return p.typeSuffixes(tr)
		}
		if len(params) == 1 {
			tr = params[0]
			return p.typeSuffixes(tr)
		}
		tr.Kind = ast.TypeTuple
		tr.Args = params
		return p.typeSuffixes(tr)
	case lexer.TokLBracket:
		p.pos++
		tr.Kind = ast.TypeTuple
		for !p.at(lexer.TokRBracket) && !p.at(lexer.TokEOF) {
			tr.Args = append(tr.Args, p.parseTypeRef())
			if !p.eat(lexer.TokComma) {
				break
			}
		}
		p.expect(lexer.TokRBracket)
		return p.typeSuffixes(tr)
	case lexer.TokAuto:
		p.pos++
		tr.Kind = ast.TypeNamed
		tr.Name = "auto"
		return p.typeSuffixes(tr)
	case lexer.TokInt:
		// Integer literal used as a generic argument (e.g. array<i32, 4>).
		p.pos++
		tr.Kind = ast.TypeNamed
		tr.Name = xm.U(start.IntVal)
		return p.typeSuffixes(tr)
	case lexer.TokRecv:
		// `<-chan<T>`
		p.pos++
		if !p.at(lexer.TokChan) {
			t := p.tok()
			p.errorf(t.Pos.Line, t.Pos.Col, "expected chan after <- in type")
			tr.Kind = ast.TypeNamed
			tr.Name = "?"
			return tr
		}
		p.pos++
		tr.Kind = ast.TypeNamed
		tr.Name = "<-chan"
		if p.at(lexer.TokLt) {
			args, _ := p.parseTypeArgs()
			tr.Args = args
		}
		return p.typeSuffixes(tr)
	case lexer.TokChan:
		p.pos++
		tr.Kind = ast.TypeNamed
		if p.eat(lexer.TokRecv) {
			tr.Name = "chan<-"
		} else {
			tr.Name = "chan"
		}
		if p.at(lexer.TokLt) {
			args, _ := p.parseTypeArgs()
			tr.Args = args
		}
		return p.typeSuffixes(tr)
	}
	if !(lexer.IsTypeKeyword(start.Kind) || start.Kind == lexer.TokIdent || start.Kind == lexer.TokIntType || start.Kind == lexer.TokUintType) {
		t := p.tok()
		p.errorf(t.Pos.Line, t.Pos.Col, "expected type, got %s", p.describe(t))
		tr.Kind = ast.TypeNamed
		tr.Name = "?"
		return tr
	}
	p.pos++
	tr.Kind = ast.TypeNamed
	tr.Name = start.Lit
	// Qualified name e.g. `std.io.File` or `mod.Type`. Builtin type keywords
	// such as `Promise` keep a following `.member` as a static method access
	// (`Promise.all(...)`).
	if start.Kind == lexer.TokIdent {
		for p.at(lexer.TokDot) && (p.peek(1).Kind == lexer.TokIdent || lexer.IsTypeKeyword(p.peek(1).Kind)) {
			p.pos++
			tr.Name = xm.StringCat(tr.Name, ".", p.tok().Lit)
			p.pos++
		}
	}
	// Module-qualified `mod.Type<T>` can also use `::`.
	for p.at(lexer.TokColonColon) && p.peek(1).Kind == lexer.TokIdent {
		p.pos++
		tr.Name = xm.StringCat(tr.Name, "::", p.tok().Lit)
		p.pos++
	}
	// Generic arguments.
	if p.at(lexer.TokLt) {
		args, _ := p.parseTypeArgs()
		tr.Args = args
	}
	return p.typeSuffixes(tr)
}

func (p *Parser) typeSuffixes(tr *ast.TypeRef) *ast.TypeRef {
	for {
		if p.eat(lexer.TokStar) {
			tr = &ast.TypeRef{Kind: ast.TypePointer, Elem: tr, Ptr: true, Base: tr.Base}
			continue
		}
		if p.eat(lexer.TokQuestion) {
			tr.Optional = true
			continue
		}
		break
	}
	return tr
}

// parseTypeArgs parses `<T1, T2>`, handling nested `>>` splitting.
func (p *Parser) parseTypeArgs() ([]*ast.TypeRef, ast.Span) {
	start := p.expect(lexer.TokLt)
	var out []*ast.TypeRef
	for !p.at(lexer.TokGt) && !p.at(lexer.TokEOF) && !p.at(lexer.TokShr) {
		out = append(out, p.parseTypeRef())
		if !p.eat(lexer.TokComma) {
			break
		}
	}
	if p.at(lexer.TokShr) {
		// Split '>>' into two '>' tokens: one closes the current argument
		// list, and the other remains for the enclosing type argument list.
		t := p.tok()
		gt1 := lexer.Token{Kind: lexer.TokGt, Lit: ">", Pos: t.Pos}
		gt2Pos := t.Pos
		gt2Pos.Col++
		gt2Pos.Offset++
		gt2 := lexer.Token{Kind: lexer.TokGt, Lit: ">", Pos: gt2Pos}
		p.toks[p.pos] = gt1
		p.toks = append(p.toks[:p.pos+1], append([]lexer.Token{gt2}, p.toks[p.pos+1:]...)...)
		p.pos++
	} else {
		p.expect(lexer.TokGt)
	}
	return out, spanFrom(start, start.Pos)
}

// typeArgStart reports whether the current token can begin a type argument
// list in an expression context (used to disambiguate `<` comparison).
func (p *Parser) typeArgStart() bool {
	return p.typeArgStartAt(p.pos)
}

// typeArgStartAt is typeArgStart for an arbitrary token index (e.g. the `<`
// that follows an identifier, before the identifier is consumed).
func (p *Parser) typeArgStartAt(start int) bool {
	if start >= len(p.toks) || p.toks[start].Kind != lexer.TokLt {
		return false
	}
	// Scan a balanced <...> and require a closing '>' followed by one of the
	// tokens legal after a type argument list in an expression.
	depth := 0
	i := start
	for i < len(p.toks) {
		k := p.toks[i].Kind
		switch k {
		case lexer.TokLt:
			depth++
		case lexer.TokGt:
			depth--
			if depth == 0 {
				if i+1 >= len(p.toks) {
					return false
				}
				next := p.toks[i+1].Kind
				return xm.IsIn(next, lexer.TokLParen, lexer.TokLBrace, lexer.TokDot, lexer.TokColonColon, lexer.TokQuestionDot, lexer.TokComma, lexer.TokRParen, lexer.TokSemicolon, lexer.TokRBracket, lexer.TokRBrace)
			}
		case lexer.TokShr:
			depth -= 2
			if depth <= 0 {
				if i+1 >= len(p.toks) {
					return false
				}
				next := p.toks[i+1].Kind
				return xm.IsIn(next, lexer.TokLParen, lexer.TokLBrace, lexer.TokDot, lexer.TokColonColon, lexer.TokQuestionDot, lexer.TokComma, lexer.TokRParen, lexer.TokSemicolon, lexer.TokRBracket, lexer.TokRBrace)
			}
		case lexer.TokIdent, lexer.TokComma, lexer.TokStar, lexer.TokDotDot:
		case lexer.TokInt:
			// 允许 `array<i32, 4>` 这样的数字泛型参数。
		default:
			if !lexer.IsTypeKeyword(k) && k != lexer.TokRecv {
				return false
			}
		}
		i++
	}
	return false
}

func parseIntLiteral(t lexer.Token) *ast.IntLit {
	return &ast.IntLit{Raw: t.Lit, Value: xm.U(t.IntVal), Suffix: t.Suffix, Radix: t.Radix,
		Base: ast.Base{Range: ast.Span{Start: t.Pos, End: t.Pos}}}
}

// helper for quoting in diagnostics
func quote(s string) string { return strconv.Quote(s) }
