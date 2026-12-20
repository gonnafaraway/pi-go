package tui

import "strings"

// Keep the model's text separate from the terminal markup. A later delta can
// complete a link, a list or a fence and change how earlier text renders.
type replyStream struct {
	files     writePreviews
	writeText string
	source    strings.Builder
	preview   string
	blocks    map[codeBlock]string
}

type codeBlock struct{ language, body string }

// Only the previous and current frame are needed. Do not retain every prefix
// of a growing code block or reuse highlights across messages or themes.
type codeFrame struct {
	previous, current map[codeBlock]string
}

func (r markdownRenderer) highlighted(body, lang string) string {
	if r.frame == nil || lang == "" || body == "" {
		return r.highlight(body, lang)
	}
	key := codeBlock{lang, body}
	if cached, ok := r.frame.current[key]; ok {
		return cached
	}
	result, ok := r.frame.previous[key]
	if !ok {
		result = r.highlight(body, lang)
	}
	if r.frame.current == nil {
		r.frame.current = make(map[codeBlock]string)
	}
	r.frame.current[key] = result
	return result
}

func (s *screen) reply(text string, stream *replyStream) string {
	r := s.renderer()
	var frame codeFrame
	if stream != nil {
		frame.previous = stream.blocks
		r.frame = &frame
	}
	result := "\n" + s.colors.style("accent").Bold(true).Render("Pi") + "   " + r.render(text)
	if stream != nil {
		stream.blocks = frame.current
	}
	return result
}

func (s *screen) finalReply(text string) string {
	// The provider can replace the last partial text, for example on retry.
	if s.stream.preview != "" && s.stream.source.String() == text {
		return s.stream.preview
	}
	return s.reply(text, nil)
}

func (s *screen) appendReply(delta string) {
	s.stream.source.WriteString(safe(delta))
	s.stream.preview = s.reply(s.stream.source.String(), &s.stream)
}
