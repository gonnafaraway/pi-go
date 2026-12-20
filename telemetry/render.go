package telemetry

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func escaped(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			_, _ = fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func attributes(a Attributes) string {
	if len(a) == 0 {
		return ""
	}
	var out strings.Builder
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	for _, k := range slices.Sorted(maps.Keys(a)) {
		buf.Reset()
		if err := encoder.Encode(a[k]); err != nil {
			continue
		}
		out.WriteByte(' ')
		out.WriteString(escaped(k))
		out.WriteByte('=')
		out.WriteString(escaped(strings.TrimSuffix(buf.String(), "\n")))
	}
	return out.String()
}

func duration(ms float64) string {
	return strconv.FormatFloat(milliseconds(ms), 'f', -1, 64) + "ms"
}

func renderSpan(out *strings.Builder, s StoredSpan, depth int) {
	indent := strings.Repeat("  ", depth)
	_, _ = fmt.Fprintf(
		out,
		"%s%s%s (%s)",
		indent,
		escaped(s.Name),
		attributes(s.Attributes),
		duration(s.EndedMS-s.StartedMS),
	)
	if s.Status.Status == "error" {
		out.WriteString(" error")
		if e := s.Status.Error; e != nil {
			_, _ = fmt.Fprintf(out, " %s: %s", escaped(e.Name), escaped(e.Message))
		}
	}
	for _, e := range s.Events {
		_, _ = fmt.Fprintf(
			out,
			"\n%s  · %s%s (+%s)",
			indent,
			escaped(e.Name),
			attributes(e.Attributes),
			duration(e.TimeMS),
		)
	}
	for _, l := range s.Links {
		_, _ = fmt.Fprintf(
			out,
			"\n%s  → link trace %s span %s%s",
			indent,
			escaped(l.TraceID),
			escaped(l.SpanID),
			attributes(l.Attributes),
		)
	}
}

// RenderTrace displays a chronological forest. A missing parent makes a span
// a root. Attribute keys are sorted because Go maps lack insertion order.
func RenderTrace(spans []StoredSpan) string {
	byID := make(map[string]StoredSpan, len(spans))
	order := make([]string, 0, len(spans))
	for _, s := range spans {
		if _, ok := byID[s.ID]; !ok {
			order = append(order, s.ID)
		}
		byID[s.ID] = s
	}
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(byID[a].StartedMS, byID[b].StartedMS) })
	type node struct {
		id    string
		depth int
	}
	var pending []node
	children := make(map[string][]string)
	for _, id := range order {
		parent := byID[id].ParentID
		if _, ok := byID[parent]; parent == "" || !ok {
			pending = append(pending, node{id: id})
		} else {
			children[parent] = append(children[parent], id)
		}
	}
	slices.Reverse(pending)
	var out strings.Builder
	for len(pending) > 0 {
		last := len(pending) - 1
		n := pending[last]
		pending = pending[:last]
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		renderSpan(&out, byID[n.id], n.depth)
		for _, id := range slices.Backward(children[n.id]) {
			pending = append(pending, node{id, n.depth + 1})
		}
	}
	return out.String()
}
