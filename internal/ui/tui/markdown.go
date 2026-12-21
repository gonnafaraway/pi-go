package tui

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	gfm "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var markdownParser = goldmark.New(goldmark.WithExtensions(
	extension.Strikethrough, extension.Table, extension.TaskList, extension.Linkify,
)).Parser()

type markdownRenderer struct {
	palette
	frame               *codeFrame
	source              []byte
	links, showLinkURLs bool
	codeIndent          string
}

func (s *screen) markdown(value string) string {
	return s.renderer().render(value)
}

func (s *screen) renderer() markdownRenderer {
	display := s.options.Display
	return markdownRenderer{
		palette: s.colors, links: s.links, showLinkURLs: display.ShowLinkURLs, codeIndent: display.CodeIndent,
	}
}

func (r markdownRenderer) render(value string) string {
	if !strings.ContainsAny(value, "#*_-+~`<>&.![\\|=\t") && !strings.Contains(value, "    ") {
		return value
	}
	r.source = []byte(value)
	root := markdownParser.Parse(text.NewReader(r.source))
	return r.blocks(root, lipgloss.NewStyle())
}

func (r markdownRenderer) blocks(parent ast.Node, style lipgloss.Style) string {
	var out strings.Builder
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		part := r.block(node, style)
		if part == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteByte('\n')
			if node.HasBlankPreviousLines() || node.PreviousSibling().Kind() == ast.KindHeading {
				out.WriteByte('\n')
			}
		}
		out.WriteString(part)
	}
	return out.String()
}

func (r markdownRenderer) block(node ast.Node, style lipgloss.Style) string {
	switch n := node.(type) {
	case *ast.Heading:
		title := r.style("mdHeading").Bold(true).Underline(n.Level == 1)
		prefix := ""
		if n.Level >= 3 {
			prefix = title.Render(strings.Repeat("#", n.Level) + " ")
		}
		return prefix + r.inline(n, title)
	case *ast.Blockquote:
		border := r.style("mdQuoteBorder").Render("│ ")
		return prefixLines(r.blocks(n, r.style("mdQuote").Italic(true)), border, border)
	case *ast.List:
		return r.list(n, style)
	case *ast.ThematicBreak:
		return r.style("mdHr").Render(strings.Repeat("─", 24))
	case *ast.FencedCodeBlock:
		return r.code(n, string(n.Language(r.source)))
	case *ast.CodeBlock:
		return r.code(n, "")
	case *gfm.Table:
		return r.table(n)
	case *ast.HTMLBlock:
		body := string(n.Lines().Value(r.source))
		if n.HasClosure() {
			body += string(n.ClosureLine.Value(r.source))
		}
		if strings.HasPrefix(strings.TrimSpace(body), "<!--") {
			return ""
		}
		return strings.TrimSuffix(body, "\n")
	default:
		return r.inline(node, style)
	}
}

func prefixLines(value, first, continuation string) string {
	return first + strings.ReplaceAll(value, "\n", "\n"+continuation)
}

func (r markdownRenderer) code(n ast.Node, lang string) string {
	const marker = "```"
	body := strings.TrimSuffix(string(n.Lines().Value(r.source)), "\n")
	body = prefixLines(r.highlighted(body, lang), r.codeIndent, r.codeIndent)
	border := r.style("mdCodeBlockBorder")
	return border.Render(marker+lang) + "\n" + body + "\n" + border.Render(marker)
}

func (r markdownRenderer) list(n *ast.List, style lipgloss.Style) string {
	var lines []string
	number := n.Start
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "- "
		if n.IsOrdered() {
			marker = strconv.Itoa(number) + ". "
			number++
		}
		part := r.blocks(item, style)
		lines = append(
			lines,
			prefixLines(part, r.style("mdListBullet").Render(marker), strings.Repeat(" ", len(marker))),
		)
	}
	sep := "\n"
	if !n.IsTight {
		sep = "\n\n"
	}
	return strings.Join(lines, sep)
}

func markdownText(value []byte) string {
	v := util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(value)))
	return safe(string(v))
}

func (r markdownRenderer) inline(parent ast.Node, style lipgloss.Style) string {
	var out strings.Builder
	for c := parent.FirstChild(); c != nil; c = c.NextSibling() {
		switch n := c.(type) {
		case *ast.Text:
			out.WriteString(style.Render(markdownText(n.Value(r.source))))
			if n.SoftLineBreak() || n.HardLineBreak() {
				out.WriteByte('\n')
			}
		case *ast.String:
			out.WriteString(style.Render(safe(string(n.Value))))
		case *ast.Emphasis:
			em := style
			if n.Level == 2 {
				em = em.Bold(true)
			} else {
				em = em.Italic(true)
			}
			out.WriteString(r.inline(n, em))
		case *gfm.Strikethrough:
			out.WriteString(r.inline(n, style.Strikethrough(true)))
		case *gfm.TaskCheckBox:
			label := "[ ] "
			if n.IsChecked {
				label = "[x] "
			}
			out.WriteString(r.style("mdListBullet").Render(label))
		case *ast.CodeSpan:
			var body strings.Builder
			for part := n.FirstChild(); part != nil; part = part.NextSibling() {
				if raw, ok := part.(*ast.Text); ok {
					body.Write(raw.Value(r.source))
				}
			}
			out.WriteString(r.style("mdCode").Render(strings.ReplaceAll(body.String(), "\n", " ")))
		case *ast.Link:
			label := r.inline(n, r.style("mdLink").Underline(true))
			out.WriteString(r.link(label, markdownText(n.Destination)))
		case *ast.AutoLink:
			label := r.style("mdLink").Underline(true).Render(safe(string(n.Label(r.source))))
			target := safe(string(n.URL(r.source)))
			if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(target, "mailto:") {
				target = "mailto:" + target
			}
			out.WriteString(r.link(label, target))
		case *ast.Image:
			out.WriteString(r.style("mdLink").Render("[image: " + ansi.Strip(r.inline(n, style)) + "]"))
		case *ast.RawHTML:
			raw := string(n.Segments.Value(r.source))
			if !strings.HasPrefix(raw, "<!--") {
				out.WriteString(style.Render(raw))
			}
		}
	}
	return out.String()
}
