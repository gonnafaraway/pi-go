package tui

import syntax "github.com/alecthomas/chroma/v2"

func markdownSourceRules() syntax.Rules {
	return syntax.Rules{"root": {
		{Pattern: `^ {0,3}#{1,6}[ \t]+[^\n]*`, Type: syntax.Keyword},
		{Pattern: `^ {0,3}(?:[-+*>]|\d+[.)])[ \t]+`, Type: syntax.Operator},
		{Pattern: "`+[^`\\n]*`+", Type: syntax.LiteralString},
		{Pattern: `!?\[[^\]\n]*\]\([^)\n]*\)`, Type: syntax.NameFunction},
		{Pattern: `(?:\*\*[^*\n]+\*\*|__[^_\n]+__)`, Type: syntax.NameClass},
		{Pattern: "[^!\\x5b`*_\\n]+|[\\s\\S]", Type: syntax.Text},
	}}
}

func lessSourceRules() syntax.Rules {
	return syntax.Rules{"root": {
		{Pattern: `//[^\n]*|/\*(?:[^*]|\*(?!/))*\*/`, Type: syntax.Comment},
		{Pattern: `"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'`, Type: syntax.LiteralString},
		{Pattern: `@[\w-]+|@\{[\w-]+\}`, Type: syntax.NameVariable},
		{Pattern: `#[a-fA-F0-9]{3,8}\b|\d+(?:\.\d+)?(?:%|[a-z]+)?`, Type: syntax.LiteralNumber},
		{Pattern: `[.#][\w-]+`, Type: syntax.NameClass},
		{Pattern: `[\w-]+(?=\s*:)`, Type: syntax.Keyword},
		{Pattern: `[\w-]+(?=\()`, Type: syntax.NameFunction},
		{Pattern: `[{}:;(),]`, Type: syntax.Punctuation},
		{Pattern: `\s+|[\w-]+|.`, Type: syntax.Text},
	}}
}
