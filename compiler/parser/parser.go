// Package parser builds xmcpp ASTs with a recursive-descent parser.
package parser

import (
	"fmt"
	"github.com/xmcpp/xmcpp/compiler/ast"
	"github.com/xmcpp/xmcpp/compiler/diag"
	"github.com/xmcpp/xmcpp/compiler/lexer"
)

// Parser holds tokens and diagnostic state.
type Parser struct {
	file string
	toks []lexer.Token
	pos  int
	Diag *diag.List
	// AllowNoSemi permits expression-terminated lines used by REPL input.
	TemplateMode bool
}

// New creates a parser for a token stream.
func New(file string, toks []lexer.Token, list *diag.List) *Parser {
	if list == nil {
		list = &diag.List{}
	}
	return &Parser{file: file, toks: toks, Diag: list}
}

// Parse parses an entire source file.
func Parse(file, src string, list *diag.List) *ast.File {
	lx := lexer.New(file, src, list)
	var toks []lexer.Token
	for {
		t := lx.Next()
		toks = append(toks, t)
		if t.Kind == lexer.TokEOF {
			break
		}
	}
	p := New(file, toks, list)
	return p.ParseFile()
}

func (p *Parser) tok() lexer.Token {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}

func (p *Parser) peek(offset int) lexer.Token {
	i := p.pos + offset
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	if i < 0 {
		return p.toks[0]
	}
	return p.toks[i]
}

func (p *Parser) at(k lexer.Kind) bool { return p.tok().Kind == k }

func (p *Parser) eat(k lexer.Kind) bool {
	if p.at(k) {
		p.pos++
		return true
	}
	return false
}

func (p *Parser) expect(k lexer.Kind) lexer.Token {
	t := p.tok()
	if t.Kind == k {
		p.pos++
		return t
	}
	if k == lexer.TokIdent && isContextualIdent(t.Kind) {
		p.pos++
		return lexer.Token{Kind: lexer.TokIdent, Lit: t.Lit, Pos: t.Pos, IntVal: t.IntVal, Float: t.Float, Str: t.Str, Char: t.Char, Suffix: t.Suffix, Radix: t.Radix}
	}
	p.Diag.Errorf(p.file, t.Pos.Line, t.Pos.Col, "expected %s, got %s", lexer.KindName(k), p.describe(t))
	// Recover: if the current token cannot be what the caller expects, consume
	// it so parsing can make progress (but never consume EOF).
	if t.Kind != lexer.TokEOF && !p.couldStart(k, t.Kind) {
		p.pos++
	}
	return t
}

// couldStart reports whether token k could plausibly be the same token as t
// after a syntax error, avoiding loops where expect() would keep returning
// the same token.
func (p *Parser) couldStart(k, got lexer.Kind) bool {
	if k == lexer.TokIdent && (lexer.IsTypeKeyword(got) || got == lexer.TokPromise || got == lexer.TokErrorType) {
		return true
	}
	if k == lexer.TokSemicolon && (got == lexer.TokRBrace || got == lexer.TokEOF) {
		return true
	}
	return false
}

func isIdentToken(k lexer.Kind) bool {
	return k == lexer.TokIdent || isContextualIdent(k)
}

// isContextualIdent reports keywords that may also be used as ordinary
// identifiers (e.g. `out` is commonly used as a variable name in stdlib).
func isContextualIdent(k lexer.Kind) bool {
	switch k {
	case lexer.TokOut, lexer.TokDefault, lexer.TokFrom, lexer.TokModule, lexer.TokImport:
		return true
	}
	return false
}

func (p *Parser) describe(t lexer.Token) string {
	if t.Kind == lexer.TokEOF {
		return "end of file"
	}
	if t.Kind == lexer.TokIdent {
		return "identifier " + t.Lit
	}
	return "'" + t.Text() + "'"
}

func (p *Parser) posOf(t lexer.Token) ast.Pos { return t.Pos }

func spanOf(start lexer.Token, end lexer.Token) ast.Span {
	ep := end.Pos
	if ep.File == "" {
		ep = start.Pos
	} else {
		ep.Offset += ep.Len
		ep.Col += ep.Len
	}
	return ast.Span{Start: start.Pos, End: ep}
}

func spanFrom(start lexer.Token, end ast.Pos) ast.Span {
	return ast.Span{Start: start.Pos, End: end}
}

func spanTo(start lexer.Token, end ast.Pos) ast.Span {
	return ast.Span{Start: start.Pos, End: end}
}

func (p *Parser) spanFromNode(start lexer.Token, n ast.Node) ast.Span {
	if n == nil {
		return ast.Span{Start: start.Pos, End: start.Pos}
	}
	return ast.Span{Start: start.Pos, End: n.Span().End}
}

func (p *Parser) errorf(line, col int, format string, args ...any) {
	p.Diag.Errorf(p.file, line, col, format, args...)
}

func (p *Parser) warn(line, col int, format string, args ...any) {
	p.Diag.Warn(p.file, line, col, fmt.Sprintf(format, args...))
}

func (p *Parser) recoverTop() {
	for !p.at(lexer.TokEOF) {
		if p.eat(lexer.TokSemicolon) {
			return
		}
		if p.at(lexer.TokRBrace) {
			p.pos++
			return
		}
		p.pos++
	}
}

func (p *Parser) recoverBlock() {
	depth := 0
	for !p.at(lexer.TokEOF) {
		switch p.tok().Kind {
		case lexer.TokLBrace:
			depth++
		case lexer.TokRBrace:
			if depth == 0 {
				return
			}
			depth--
			if depth == 0 {
				p.pos++
				return
			}
		case lexer.TokSemicolon:
			if depth == 0 {
				p.pos++
				return
			}
		}
		p.pos++
	}
}

func (p *Parser) skipSourceText() string {
	return ""
}
