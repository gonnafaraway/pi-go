package mcp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type headerBinding struct {
	path   []string
	header string
}

func encodeHeader(name string) string {
	if name != strings.TrimSpace(name) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 || r > 126 }) ||
		strings.HasPrefix(name, "=?base64?") && strings.HasSuffix(name, "?=") {
		name = "=?base64?" + base64.StdEncoding.EncodeToString([]byte(name)) + "?="
	}
	return name
}

func primitive(kind any) bool {
	if union, ok := kind.([]any); ok {
		kind = nil
		for _, item := range union {
			if item == "null" {
				continue
			}
			if kind != nil || item == nil {
				return false
			}
			kind = item
		}
	}
	switch kind {
	case "string", "integer", "boolean":
		return true
	default:
		return false
	}
}

var headerToken = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

type schemaHeaders struct {
	bindings []headerBinding
	seen     map[string]bool
}

func toolHeaders(schema object) ([]headerBinding, bool) {
	h := schemaHeaders{seen: make(map[string]bool)}
	if !h.visit(schema, []string{}, 0) {
		return nil, false
	}
	return h.bindings, true
}

// Only properties can extend a path. Traverse other schema keywords with a nil
// path to reject misplaced annotations without treating example data as schemas.
func (h *schemaHeaders) visit(value any, path []string, depth int) bool {
	if depth > 64 {
		return true
	}
	if list, ok := value.([]any); ok {
		for _, item := range list {
			if !h.visit(item, nil, depth+1) {
				return false
			}
		}
		return true
	}
	schema, ok := value.(object)
	if !ok {
		return true
	}
	if raw, present := schema["x-mcp-header"]; present {
		header, _ := raw.(string)
		key := strings.ToLower(header)
		if len(path) == 0 || !headerToken.MatchString(header) || h.seen[key] || !primitive(schema["type"]) {
			return false
		}
		h.seen[key] = true
		h.bindings = append(
			h.bindings,
			headerBinding{path: append([]string(nil), path...), header: "Mcp-Param-" + header},
		)
	}
	for key, child := range schema {
		switch key {
		case "x-mcp-header", "const", "default", "enum", "examples":
			continue
		case "properties":
			if props, ok := child.(object); ok && path != nil {
				for name, prop := range props {
					if !h.visit(prop, append(path, name), depth+1) {
						return false
					}
				}
				continue
			}
		}
		if !h.visit(child, nil, depth+1) {
			return false
		}
	}
	return true
}

func addToolHeaders(headers http.Header, bindings []headerBinding, args any) error {
	if len(bindings) == 0 {
		return nil
	}
	if raw, ok := args.(json.RawMessage); ok {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return err
		}
	}
	for _, b := range bindings {
		value := args
		for _, key := range b.path {
			obj, _ := value.(object)
			value = obj[key]
		}
		switch v := value.(type) {
		case string:
			headers.Set(b.header, encodeHeader(v))
		case bool:
			headers.Set(b.header, strconv.FormatBool(v))
		case json.Number:
			if n, err := v.Int64(); err == nil {
				headers.Set(b.header, strconv.FormatInt(n, 10))
			} else if f, err := v.Float64(); err == nil && math.Trunc(f) == f && math.Abs(f) < 1<<53 {
				headers.Set(b.header, strconv.FormatFloat(f, 'f', -1, 64))
			}
		}
	}
	return nil
}
