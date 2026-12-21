package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	js "github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type (
	Validator struct{ root *js.Schema }
	Issue     struct {
		Path    string `json:"path"`
		Keyword string `json:"keyword"`
		Message string `json:"message"`
	}
)
type offline struct{}

func (offline) Load(string) (any, error) { return nil, errors.New("external schema loading disabled") }

func Compile(doc any) (*Validator, error) {
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var raw any
	if err = json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	compiler := js.NewCompiler()
	compiler.UseLoader(offline{})
	compiler.AssertFormat()
	const uri = "https://pi.invalid/schema.json"
	if err = compiler.AddResource(uri, raw); err != nil {
		return nil, err
	}
	root, err := compiler.Compile(uri)
	if err != nil {
		return nil, err
	}
	return &Validator{root}, nil
}

func (v *Validator) Check(value any) bool { return v.root.Validate(value) == nil }

func (v *Validator) Errors(value any) []Issue {
	issues := []Issue{}
	err := v.root.Validate(value)
	if err == nil {
		return issues
	}
	var failure *js.ValidationError
	if !errors.As(err, &failure) {
		return []Issue{{Message: err.Error()}}
	}
	printer := message.NewPrinter(language.English)
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var visit func(*js.ValidationError)
	visit = func(e *js.ValidationError) {
		if len(e.Causes) > 0 {
			for _, child := range e.Causes {
				visit(child)
			}
			return
		}
		path := ""
		for _, k := range e.InstanceLocation {
			path += "/" + escape.Replace(k)
		}
		switch k := e.ErrorKind.(type) {
		case *kind.Required:
			for _, name := range k.Missing {
				issues = append(issues, Issue{path + "/" + escape.Replace(name), "required", "missing"})
			}
		case *kind.AdditionalProperties:
			for _, name := range k.Properties {
				issues = append(
					issues,
					Issue{path + "/" + escape.Replace(name), "additionalProperties", "unknown field"},
				)
			}
		default:
			issues = append(issues, Issue{path, strings.Join(k.KeywordPath(), "/"), k.LocalizedString(printer)})
		}
	}
	visit(failure)
	return issues
}

// Parse converts loose tool arguments on a private copy and checks the result.
func (v *Validator) Parse(raw json.RawMessage) (json.RawMessage, error) {
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON arguments")
	}
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	budget := 100000
	value = convert(v.root, value, 0, &budget)
	if issues := v.Errors(value); len(issues) > 0 {
		var lines []string
		for _, issue := range issues {
			path := strings.TrimPrefix(issue.Path, "/")
			path = strings.NewReplacer("/", ".", "~1", "/", "~0", "~").Replace(path)
			if path == "" {
				path = "root"
			}
			lines = append(lines, fmt.Sprintf("  - %s: %s", path, issue.Message))
		}
		return nil, errors.New(strings.Join(lines, "\n"))
	}
	return json.Marshal(value)
}
