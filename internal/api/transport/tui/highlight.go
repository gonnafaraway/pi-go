package tui

import (
	"go/scanner"
	"go/token"
	"strings"
	"unicode"
	"unicode/utf8"

	syntax "github.com/alecthomas/chroma/v2"
)

func syntaxRole(kind syntax.TokenType) string {
	switch kind {
	case syntax.GenericInserted:
		return "toolDiffAdded"
	case syntax.GenericDeleted:
		return "toolDiffRemoved"
	case syntax.KeywordConstant, syntax.NameConstant:
		return "syntaxNumber"
	case syntax.KeywordType, syntax.NameClass, syntax.NameException, syntax.NameNamespace:
		return "syntaxType"
	case syntax.NameTag:
		return "syntaxPunctuation"
	case syntax.NameAttribute, syntax.NameProperty:
		return "syntaxVariable"
	}
	switch kind.SubCategory() {
	case syntax.LiteralNumber:
		return "syntaxNumber"
	case syntax.LiteralString:
		return "syntaxString"
	case syntax.NameBuiltin:
		return "syntaxType"
	case syntax.NameFunction:
		return "syntaxFunction"
	case syntax.NameVariable:
		return "syntaxVariable"
	case syntax.CommentPreproc:
		return "muted"
	}
	switch kind.Category() {
	case syntax.Keyword:
		return "syntaxKeyword"
	case syntax.Comment:
		return "syntaxComment"
	case syntax.Operator:
		return "syntaxOperator"
	case syntax.Punctuation:
		return "syntaxPunctuation"
	}
	return "text"
}

// Bound grammar work, and fall back to the original text if a lexer
// normalizes whitespace or cannot represent an incomplete snippet.
func (p palette) highlight(code, language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "" || len(code) > 64<<10 {
		return p.style("mdCodeBlock").Render(code)
	}
	if language == "go" || language == "golang" {
		return p.goSource(code)
	}
	lexer := grammars()[language]
	if lexer == nil {
		return p.style("mdCodeBlock").Render(code)
	}
	if highlighted, ok := p.colorTokens(lexer, code); ok {
		return highlighted
	}
	return p.style("mdCodeBlock").Render(code)
}

func (p palette) colorTokens(lexer syntax.Lexer, code string) (text string, ok bool) {
	// Some grammars delegate to lexers defined in Go rather than XML.
	// An unavailable delegate must leave the original code visible.
	defer func() {
		if recover() != nil {
			text, ok = "", false
		}
	}()
	tokens, err := lexer.Tokenise(nil, code)
	if err != nil {
		return "", false
	}
	var out strings.Builder
	role := ""
	start, pos := 0, 0
	flush := func() {
		if start != pos {
			p.writeToken(&out, role, code[start:pos])
			start = pos
		}
	}
	budget := 2*len(code) + 64
	for token := tokens(); token != syntax.EOF; token = tokens() {
		budget--
		if budget < 0 {
			return "", false
		}
		if !strings.HasPrefix(code[pos:], token.Value) {
			// A line-oriented grammar can append a synthetic final newline.
			trimmed, ok := strings.CutSuffix(token.Value, "\n")
			if !ok || trimmed != code[pos:] {
				return "", false
			}
			token.Value = trimmed
		}
		next := syntaxRole(token.Type)
		if next != role {
			flush()
			role = next
		}
		pos += len(token.Value)
	}
	flush()
	return out.String(), pos == len(code)
}

func (p palette) writeToken(out *strings.Builder, role, text string) {
	style := p.style(role).TabWidth(-1)
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			out.WriteByte('\n')
		}
		if line != "" {
			out.WriteString(style.Render(line))
		}
	}
}

func (p palette) goSource(code string) string {
	var s scanner.Scanner
	file := token.NewFileSet().AddFile("snippet.go", -1, len(code))
	s.Init(file, []byte(code), nil, scanner.ScanComments)
	var out strings.Builder
	pos := 0
	for {
		start, kind, literal := s.Scan()
		if kind == token.EOF {
			break
		}
		if kind == token.SEMICOLON && literal == "\n" {
			continue
		}
		offset := file.Offset(start)
		if literal == "" {
			literal = kind.String()
		}
		if offset < pos || !strings.HasPrefix(code[offset:], literal) {
			return p.style("mdCodeBlock").Render(code)
		}
		out.WriteString(code[pos:offset])
		pos = offset + len(literal)
		p.writeToken(&out, goRole(kind, literal, code[pos:]), literal)
	}
	out.WriteString(code[pos:])
	return out.String()
}

func goRole(kind token.Token, lit, rest string) string {
	switch kind {
	case token.CHAR, token.STRING:
		return "syntaxString"
	case token.INT, token.FLOAT, token.IMAG:
		return "syntaxNumber"
	case token.COMMENT:
		return "syntaxComment"
	case token.LPAREN,
		token.RPAREN,
		token.LBRACK,
		token.RBRACK,
		token.LBRACE,
		token.RBRACE,
		token.COMMA,
		token.PERIOD,
		token.SEMICOLON,
		token.COLON:
		return "syntaxPunctuation"
	case token.IDENT:
		switch lit {
		case "true", "false", "nil", "iota":
			return "syntaxNumber"
		case "bool",
			"byte",
			"rune",
			"int",
			"int8",
			"int16",
			"int32",
			"int64",
			"uint",
			"uint8",
			"uint16",
			"uint32",
			"uint64",
			"uintptr",
			"float32",
			"float64",
			"complex64",
			"complex128",
			"string",
			"error",
			"any",
			"comparable":
			return "syntaxType"
		}
		if strings.HasPrefix(strings.TrimLeft(rest, " \t"), "(") {
			return "syntaxFunction"
		}
		first, _ := utf8.DecodeRuneInString(lit)
		if unicode.IsUpper(first) {
			return "syntaxType"
		}
		return "syntaxVariable"
	}
	if kind.IsKeyword() {
		return "syntaxKeyword"
	}
	if kind.IsOperator() {
		return "syntaxOperator"
	}
	return "text"
}
