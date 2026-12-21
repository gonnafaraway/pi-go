package extensions

import (
	"context"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func (l Loader) VirtualModels(paths []string) []catalog.Model {
	var models []catalog.Model
	for _, path := range paths {
		if rt := l.modules[path].runtime; rt != nil {
			models = append(models, rt.virtuals...)
		}
	}
	return models
}

// BindModels publishes changes only after the current JS call has settled.
func (s *Set) BindModels(lookup func(string, string) (catalog.Model, bool), publish func([]catalog.Model) error) {
	changed := func() error {
		var models []catalog.Model
		for _, rt := range s.modules {
			models = append(models, rt.virtuals...)
		}
		return publish(models)
	}
	for _, rt := range s.modules {
		rt.findModel, rt.modelChanged = lookup, changed
	}
}

func (s *Set) Route(ctx context.Context, req catalog.RouteRequest) (catalog.Route, error) {
	var result catalog.Route
	for _, rt := range s.modules {
		for _, model := range rt.virtuals {
			if model.Provider == req.Model.Provider && model.ID == req.Model.ID {
				_, err := rt.call(ctx, object{"type": "route", "request": req}, &result)
				return result, err
			}
		}
	}
	return result, fmt.Errorf("unknown virtual model %s/%s", req.Model.Provider, req.Model.ID)
}
