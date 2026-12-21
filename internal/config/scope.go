package config

import (
	"io"

	"github.com/bmatcuk/doublestar/v4"
)

func (o *Options) resolveScope(w io.Writer) error {
	req := o.modelRequest()
	err := req.ResolveScope(w, doublestar.Match)
	o.Provider, o.Model, o.Thinking = req.Provider, req.Model, req.Thinking
	o.Scope, o.scopedThinking = req.Scope, req.ScopedThinking
	return err
}
