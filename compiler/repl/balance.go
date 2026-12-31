// Package repl implements the interactive xmcpp read-eval-print loop.
package repl

import (
	"strings"
	"unicode"
)

// tokenKind classifies the lightweight tokens used by NeedsMore.
type scanKind int

const (
	scanWord scanKind = iota
	scanLiteral
	scanSymbol
)

type scanToken struct {
	kind scanKind
	text string
}

// NeedsMore reports whether src is syntactically incomplete and the REPL
// should show the continuation prompt ("... ") instead of evaluating it.
//
// It tracks lexical state (strings, chars, template strings, comments),
// delimiter depth and continuation operators at the end of the input, plus
// a few structural forms such as `if (cond)` or `void f()` that still need a
// body on a following line.
func NeedsMore(src string) bool {
	if strings.TrimSpace(src) == "" {
		return false
	}
	res := scanSource(src)
	if res.unclosedComment || res.unclosedQuote || res.unclosedTemplate {
		return true
	}
	if len(res.delims) > 0 {
		return true
	}
	if res.endsWithContinuationOp {
		return true
	}
	return needsBody(res.tokens)
}

type scanResult struct {
	tokens                 []scanToken
	delims                 []byte
	unclosedComment        bool
	unclosedQuote          bool
	unclosedTemplate       bool
	endsWithContinuationOp bool
}

var continuationOps = map[string]bool{
	"+": true, "-": true, "*": true, "/": true, "%": true,
	"=": true, ",": true, ".": true, "?": true, ":": true,
	"||": true, "&&": true, "|": true, "&": true, "^": true,
	"+=": true, "-=": true, "*=": true, "/=": true, "%=": true,
	"&=": true, "|=": true, "^=": true, "<<=": true, ">>=": true,
	"==": true, "!=": true, "<=": true, ">=": true,
	"??": true, "->": true, "<<": true, ">>": true, "?.": true,
}

// multiCharOps ordered longest first so greedy matching works.
var multiCharOps = []string{
	"<<=", ">>=", "...", "..=",
	"||", "&&", "??", "->", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=",
	"<<", ">>", "==", "!=", "<=", ">=", "++", "--", "?.", "..",
}

func scanSource(src string) scanResult {
	var res scanResult
	var tok strings.Builder
	flush := func() {
		if tok.Len() > 0 {
			res.tokens = append(res.tokens, scanToken{kind: scanWord, text: tok.String()})
			tok.Reset()
		}
	}
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		// Whitespace.
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			flush()
			i++
			continue
		}
		// Line comment.
		if c == '/' && i+1 < n && src[i+1] == '/' {
			flush()
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment.
		if c == '/' && i+1 < n && src[i+1] == '*' {
			flush()
			i += 2
			closed := false
			for i+1 < n {
				if src[i] == '*' && src[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				res.unclosedComment = true
				return res
			}
			continue
		}
		// Double-quoted string.
		if c == '"' {
			flush()
			start := i
			i++
			closed := false
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '"' {
					i++
					closed = true
					break
				}
				if src[i] == '\n' {
					// Strings may not span raw newlines; leave it unclosed so
					// malformed input gets reported instead of hanging.
					break
				}
				i++
			}
			if !closed {
				res.unclosedQuote = true
				return res
			}
			res.tokens = append(res.tokens, scanToken{kind: scanLiteral, text: src[start:i]})
			continue
		}
		// Char literal.
		if c == '\'' {
			flush()
			start := i
			i++
			closed := false
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '\'' {
					i++
					closed = true
					break
				}
				if src[i] == '\n' {
					break
				}
				i++
			}
			if !closed {
				res.unclosedQuote = true
				return res
			}
			res.tokens = append(res.tokens, scanToken{kind: scanLiteral, text: src[start:i]})
			continue
		}
		// Backtick template string.
		if c == '`' {
			flush()
			start := i
			i++
			closed := false
			for i < n {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '`' {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				res.unclosedTemplate = true
				return res
			}
			res.tokens = append(res.tokens, scanToken{kind: scanLiteral, text: src[start:i]})
			continue
		}
		// Identifiers / keywords (including unicode letters).
		if c == '_' || unicode.IsLetter(rune(c)) || c >= 0x80 {
			flush()
			start := i
			for i < n && (isIdentChar(src, i)) {
				_, sz := decodeRuneAt(src, i)
				i += sz
			}
			res.tokens = append(res.tokens, scanToken{kind: scanWord, text: src[start:i]})
			continue
		}
		// Numbers (kept as literals; also consume fractional/exponent parts so
		// `1.5` does not look like a trailing `.` continuation token).
		if c >= '0' && c <= '9' {
			flush()
			start := i
			for i < n && (isDigit(src[i]) || src[i] == '_') {
				i++
			}
			if i < n && src[i] == '.' && i+1 < n && isDigit(src[i+1]) {
				i++
				for i < n && (isDigit(src[i]) || src[i] == '_') {
					i++
				}
			}
			if i < n && (src[i] == 'e' || src[i] == 'E') {
				j := i + 1
				if j < n && (src[j] == '+' || src[j] == '-') {
					j++
				}
				if j < n && isDigit(src[j]) {
					i = j
					for i < n && isDigit(src[i]) {
						i++
					}
				}
			}
			for i < n && unicode.IsLetter(rune(src[i])) {
				i++
			}
			res.tokens = append(res.tokens, scanToken{kind: scanLiteral, text: src[start:i]})
			continue
		}
		// Punctuators / operators.
		matched := ""
		for _, op := range multiCharOps {
			if strings.HasPrefix(src[i:], op) {
				matched = op
				break
			}
		}
		if matched == "" {
			matched = string(c)
		}
		if len(matched) == 1 {
			switch c {
			case '(', '[', '{':
				res.delims = append(res.delims, c)
			case ')', ']', '}':
				if len(res.delims) > 0 {
					open := res.delims[len(res.delims)-1]
					if (open == '(' && c == ')') || (open == '[' && c == ']') || (open == '{' && c == '}') {
						res.delims = res.delims[:len(res.delims)-1]
					}
				}
			}
		}
		res.tokens = append(res.tokens, scanToken{kind: scanSymbol, text: matched})
		i += len(matched)
	}
	flush()
	if len(res.tokens) > 0 {
		last := res.tokens[len(res.tokens)-1]
		if last.kind == scanSymbol && continuationOps[last.text] {
			res.endsWithContinuationOp = true
		}
	}
	return res
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func decodeRuneAt(s string, i int) (rune, int) {
	for sz := 1; sz <= 4 && i+sz <= len(s); sz++ {
		r := []rune(s[i : i+sz])
		if len(r) == 1 && r[0] != unicode.ReplacementChar {
			return r[0], sz
		}
	}
	return rune(s[i]), 1
}

func isIdentChar(s string, i int) bool {
	c := s[i]
	if c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return true
	}
	if c >= 0x80 {
		r, _ := decodeRuneAt(s, i)
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	return false
}

// needsBody inspects structural forms that end in a balanced token sequence
// but still require a following body/block.
func needsBody(tokens []scanToken) bool {
	if len(tokens) == 0 {
		return false
	}
	// A trailing `else`, `try`, `finally` or `do` needs a following statement.
	last := tokens[len(tokens)-1]
	if last.kind == scanWord {
		switch last.text {
		case "else", "try", "finally", "do":
			return true
		}
	}
	// `class Foo`, `struct Foo`, `interface Foo`, `enum Foo` without `{`.
	first := tokens[0]
	if first.kind == scanWord {
		switch first.text {
		case "class", "struct", "interface", "enum":
			for _, t := range tokens {
				if t.kind == scanSymbol && t.text == "{" {
					return false
				}
			}
			return true
		case "do":
			// `do { ... }` is incomplete until its trailing `while (cond)`.
			hasWhile := false
			for _, t := range tokens {
				if t.kind == scanWord && t.text == "while" {
					hasWhile = true
					break
				}
			}
			if !hasWhile {
				return true
			}
		}
	}
	// Inputs ending with ')' are continuation candidates when they are a
	// control-statement header or a function declaration header that still
	// needs a body on a following line. Check those header shapes before
	// scanning for semicolons, since a `for` header contains `;` tokens.
	if last.kind == scanSymbol && last.text == ")" {
		// Control-statement header: `if (cond)`, `while (cond)`, `for (...)`,
		// `else if (cond)`. Only incomplete when the final ')' closes the
		// header itself, not a one-line body like `if (x) println(1)`.
		if startsControlHeader(tokens) && matchingParenIndex(tokens) == len(tokens)-1 {
			return true
		}
		hasBraceOrSemi := false
		for _, t := range tokens {
			if t.kind == scanSymbol && (t.text == "{" || t.text == ";") {
				hasBraceOrSemi = true
				break
			}
		}
		if hasBraceOrSemi {
			return false
		}
		// Function declaration header: `Type name(params)` or
		// `Type<...> name(params)`.
		if looksLikeDeclHeader(tokens) {
			return true
		}
	}
	return false
}

// startsControlHeader reports whether tokens begin a control-statement header,
// optionally preceded by `else`.
func startsControlHeader(tokens []scanToken) bool {
	i := 0
	for i < len(tokens) && tokens[i].kind == scanWord && tokens[i].text == "else" {
		i++
	}
	if i >= len(tokens) || tokens[i].kind != scanWord {
		return false
	}
	switch tokens[i].text {
	case "if", "while", "for", "switch", "catch":
		return true
	}
	return false
}

func matchingParenIndex(tokens []scanToken) int {
	depth := 0
	for i, t := range tokens {
		if t.kind != scanSymbol {
			continue
		}
		switch t.text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

var declKeyword = map[string]bool{
	"void": true, "auto": true, "const": true, "export": true, "async": true,
	"extern": true, "static": true, "virtual": true, "override": true, "final": true,
	"i8": true, "i16": true, "i32": true, "i64": true, "i128": true,
	"u8": true, "u16": true, "u32": true, "u64": true, "u128": true,
	"byte": true, "char": true, "f64": true, "bool": true, "string": true,
	"decimal": true, "array": true, "vector": true, "map": true, "set": true,
	"optional": true, "unknown": true, "error": true, "Promise": true,
}

// looksLikeDeclHeader reports whether tokens look like a function declaration
// header ending at the final ')' (for example `void greet()` or `i32 add(a)`).
func looksLikeDeclHeader(tokens []scanToken) bool {
	if len(tokens) < 3 {
		return false
	}
	// Skip leading modifiers/decorators roughly.
	i := 0
	for i < len(tokens) && tokens[i].kind == scanWord && (tokens[i].text == "export" || tokens[i].text == "async" || tokens[i].text == "static" || tokens[i].text == "extern" || tokens[i].text == "virtual" || tokens[i].text == "override" || tokens[i].text == "final") {
		i++
	}
	if i >= len(tokens) || tokens[i].kind != scanWord {
		return false
	}
	// Skip the return type name plus any generic arguments and pointer or
	// optional markers (`vector<i32> f()`, `i32* p()`).
	j := i + 1
	for j < len(tokens) && tokens[j].kind == scanSymbol && (tokens[j].text == "*" || tokens[j].text == "?") {
		j++
	}
	if j < len(tokens) && tokens[j].kind == scanSymbol && tokens[j].text == "<" {
		depth := 1
		j++
		for j < len(tokens) && depth > 0 {
			if tokens[j].kind == scanSymbol {
				if tokens[j].text == "<" {
					depth++
				} else if tokens[j].text == ">" {
					depth--
				} else if tokens[j].text == ">>" {
					depth -= 2
				}
			}
			j++
		}
	}
	// A function declaration needs a name before its parameter list. This
	// excludes type conversions such as `i32(3.5)` or `string(5)`, where `(`
	// immediately follows the type.
	if j >= len(tokens) || tokens[j].kind != scanWord {
		return false
	}
	return hasTopLevelParenPair(tokens, j+1)
}

func hasTopLevelParenPair(tokens []scanToken, from int) bool {
	found := false
	for i := from; i < len(tokens); i++ {
		if tokens[i].kind != scanSymbol {
			continue
		}
		if tokens[i].text == "(" {
			idx := matchingParenIndex(tokens[i:])
			if idx >= 0 && i+idx == len(tokens)-1 {
				found = true
			}
			break
		}
		if tokens[i].text == ";" || tokens[i].text == "=" || tokens[i].text == "{" {
			return false
		}
	}
	return found
}
