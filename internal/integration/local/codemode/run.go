// Package codemode runs JavaScript against the current conversation's tools.
package codemode

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fastschema/qjs"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/service/toolsearch"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

//go:embed runtime.js
var runtimeJS string

type storage interface {
	LoadCode() json.RawMessage
	SaveCode(json.RawMessage) error
}

type Set struct {
	resolve func(context.Context, string) bool
	runner  chat.ToolRunner
	base    chat.Tools
	log     storage
}

func New(base chat.Tools) *Set { return &Set{base: base} }

// NewLive consults an in-flight catalog only on demand. A successful
// resolution makes the selected tools available via base.Definitions.
func NewLive(base chat.Tools, resolve func(context.Context, string) bool) *Set {
	return &Set{base: base, resolve: resolve}
}

func (s *Set) SetJournal(j chat.Journal) {
	s.log, _ = j.(storage)
	if aware, ok := s.base.(interface{ SetJournal(chat.Journal) }); ok {
		aware.SetJournal(j)
	}
}

func (s *Set) Definitions() []agent.Tool {
	return append(
		s.base.Definitions(),
		agent.Tool{
			Name:        "codemode",
			Description: "Run JavaScript in an async function. Use await tools.name(args) or await batch([{id,name,args,after}]) for read-only calls. Use return, text(value) or image(dataURL) for output. Use ALL_TOOLS, store and load for discovery and state.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]string{
						"type":        "string",
						"description": "Valid JavaScript function body only, without surrounding prose. Do not copy a sentence-ending period into the code.",
					},
				},
				"required": []string{"code"},
			},
		},
	)
}

func (s *Set) Input(ctx context.Context, text, source string) (string, bool, []string, error) {
	if h, ok := s.base.(interface {
		Input(context.Context, string, string) (string, bool, []string, error)
	}); ok {
		return h.Input(ctx, text, source)
	}
	return text, false, nil, nil
}

func (s *Set) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	b, err := s.ExecuteCall(ctx, agent.Block{Name: name, Arguments: args})
	var lines []string
	for _, item := range b {
		lines = append(lines, item.Text)
	}
	return strings.Join(lines, "\n"), err
}

func (s *Set) ExecuteCall(ctx context.Context, b agent.Block) ([]agent.Block, error) {
	if b.Name != "codemode" {
		return chat.Dispatch(ctx, s.base, b)
	}
	var input struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(b.Arguments, &input) != nil && json.Unmarshal(b.Arguments, &input.Code) != nil {
		return nil, errors.New("expected JavaScript code")
	}
	return s.run(ctx, input.Code)
}

func (s *Set) call(ctx context.Context, name string, args json.RawMessage) (any, error) {
	if name == "codemode" {
		return nil, fmt.Errorf("tool %q unavailable", name)
	}
	result, err := s.runner.CallResult(ctx, s.base, agent.Block{Type: "toolCall", Name: name, Arguments: args})
	if err != nil {
		return nil, err
	}
	if result.StructuredContent != nil {
		return result.StructuredContent, nil
	}
	blocks, err := result.ModelContent(name)
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		if b.Type == "image" {
			return b, nil
		}
	}
	if len(blocks) == 1 {
		return blocks[0].Text, nil
	}
	return blocks, nil
}

func (s *Set) run(parent context.Context, code string) (output []agent.Block, err error) {
	options := struct {
		Timeout int `json:"timeout_ms"`
		Tokens  int `json:"max_output_tokens"`
	}{120000, 10000}
	first, rest, _ := strings.Cut(code, "\n")
	if raw, ok := strings.CutPrefix(first, "// @options:"); ok {
		if json.Unmarshal([]byte(raw), &options) != nil {
			return nil, errors.New("invalid @options")
		}
		code = rest
	}
	if strings.TrimSpace(code) == "" || options.Timeout < 1 || options.Timeout > 3600000 || options.Tokens < 1 ||
		options.Tokens > 4000000 {
		return nil, errors.New("invalid script or options")
	}
	// Fences can parse as tagged template literals, including substitutions.
	if strings.HasPrefix(strings.TrimSpace(code), "```") {
		return nil, errors.New("remove Markdown fences from the JavaScript body before execution")
	}
	for line := range strings.Lines(code) {
		if strings.HasPrefix(strings.TrimSpace(line), "// @options:") {
			return nil, errors.New("@options must appear first")
		}
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(options.Timeout)*time.Millisecond)
	defer cancel()
	// Wazero may trap during evaluation or cleanup when the deadline closes the module.
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("QuickJS execution interrupted")
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	dir, err := os.MkdirTemp("", "pi-js-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	rt, err := qjs.New(
		qjs.Option{
			CWD:                dir,
			Context:            ctx,
			CloseOnContextDone: true,
			MemoryLimit:        64 << 20,
			MaxStackSize:       512 << 10,
			Stdout:             io.Discard,
			Stderr:             io.Discard,
		},
	)
	if err != nil {
		return nil, err
	}
	defer rt.Close()
	rt.Context().SetFunc("resolveTools", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) != 1 || s.resolve == nil || !s.resolve(ctx, a[0].String()) {
			return t.Context().NewString(""), nil
		}
		data, err := json.Marshal(s.base.Definitions())
		if err != nil {
			return nil, err
		}
		return t.Context().NewString(string(data)), nil
	})
	rt.Context().SetFunc("rankTools", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) != 3 {
			return nil, errors.New("expected query, namespace and limit")
		}
		limit, err := strconv.Atoi(a[2].String())
		if err != nil {
			return nil, err
		}
		hits := toolsearch.Rank(s.base.Definitions(), a[0].String(), a[1].String(), limit)
		for i := range hits {
			hits[i].Parameters = nil
		}
		data, err := json.Marshal(hits)
		if err != nil {
			return nil, err
		}
		return t.Context().NewString(string(data)), nil
	})
	rt.Context().SetFunc("invokeBatch", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) != 1 {
			return nil, errors.New("expected steps")
		}
		results, err := s.batch(ctx, a[0].String())
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(results)
		if err != nil {
			return nil, err
		}
		return t.Context().NewString(string(data)), nil
	})
	rt.Context().SetFunc("invoke", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) != 2 || !json.Valid([]byte(a[1].String())) {
			return nil, errors.New("invalid tool arguments")
		}
		result, callErr := s.call(ctx, a[0].String(), json.RawMessage(a[1].String()))
		reply := map[string]any{"result": result}
		if callErr != nil {
			reply["error"] = callErr.Error()
		}
		data, e := json.Marshal(reply)
		if e != nil {
			return nil, e
		}
		return t.Context().NewString(string(data)), nil
	})
	var state json.RawMessage
	if s.log != nil {
		state = s.log.LoadCode()
	}
	spec, err := json.Marshal([]any{s.base.Definitions(), state, code})
	if err != nil {
		return nil, err
	}
	literal, err := json.Marshal(string(spec))
	if err != nil {
		return nil, err
	}
	v, err := rt.Eval("pi.js", qjs.Code(runtimeJS+"(...JSON.parse("+string(literal)+"))"))
	if err != nil {
		return nil, err
	}

	var res struct {
		Output []agent.Block
		State  json.RawMessage
		Error  string
	}
	if err = json.Unmarshal([]byte(v.String()), &res); err != nil {
		return nil, err
	}
	if res.Error != "" {
		return nil, fmt.Errorf("script failed: %s", res.Error)
	}
	if len(res.State) > 1<<20 {
		return nil, errors.New("store exceeds 1 MiB")
	}
	if s.log != nil && len(res.State) > 0 && string(res.State) != "null" {
		if err = s.log.SaveCode(res.State); err != nil {
			return nil, err
		}
	}
	if len(res.Output) == 0 {
		return agent.Text("Script completed"), nil
	}
	remaining := options.Tokens * 4
	for _, item := range res.Output {
		if item.Type == "text" && len(item.Text) > remaining {
			item.Text = string([]rune(item.Text)[:min(remaining, len([]rune(item.Text)))]) + "…"
			output = append(output, item)
			break
		}
		remaining -= len(item.Text)
		output = append(output, item)
	}
	return output, nil
}
