package tui

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"strings"
	"sync"

	syntax "github.com/alecthomas/chroma/v2"
)

// Importing the complete Chroma lexer registry reads hundreds of grammar
// headers even for non-interactive CLI commands. Keep the grammars compressed
// until the first labelled Markdown fence.
//
//go:generate go run grammar/generate.go
//go:embed grammar/lexers.zip
var grammarArchive []byte

// Match only explicit grammar names or aliases. File extension and content
// guessing can color ordinary prose and terminal output as source code.
var grammars = sync.OnceValue(func() map[string]syntax.Lexer {
	archive, err := zip.NewReader(bytes.NewReader(grammarArchive), int64(len(grammarArchive)))
	if err != nil {
		return nil
	}
	registry := syntax.NewLexerRegistry()
	byName := make(map[string]syntax.Lexer)
	for _, file := range archive.File {
		lexer, err := syntax.NewXMLLexer(archive, file.Name)
		if err != nil {
			continue
		}
		registry.Register(lexer)
		config := lexer.Config()
		byName[strings.ToLower(config.Name)] = lexer
		for _, alias := range config.Aliases {
			byName[strings.ToLower(alias)] = lexer
		}
	}
	// The embedded XML set omits Markdown and Less. Source previews must
	// preserve punctuation instead of rendering the Markdown document.
	md := syntax.MustNewLexer(&syntax.Config{Name: "Markdown"}, markdownSourceRules)
	byName["markdown"], byName["md"], byName["mkd"] = md, md, md
	byName["less"] = syntax.MustNewLexer(&syntax.Config{Name: "Less"}, lessSourceRules)
	return byName
})
