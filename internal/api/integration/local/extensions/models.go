package extensions

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

// ModelRegistry deliberately exposes model metadata and operations without
// giving a module the host's HTTP client or provider credentials.
type ModelRegistry interface {
	CurrentModel() catalog.Model
	FindModel(kind, provider, id string) (catalog.Model, bool)
	ListModels(kind, provider string, available bool) ([]catalog.Model, error)
	HasConfiguredAuth(provider string) bool
	RequestModel(context.Context, ModelRequest) (any, error)
}

type ModelRequest struct {
	Action   string          `json:"action"`
	Kind     string          `json:"kind"`
	Provider string          `json:"provider"`
	ID       string          `json:"id"`
	Input    json.RawMessage `json:"input"`
	Options  json.RawMessage `json:"options"`
}

func (r *runtime) modelValue(data json.RawMessage) (any, error) {
	if r.models == nil {
		return nil, nil
	}
	var req ModelRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	switch req.Action {
	case "current":
		m := r.models.CurrentModel()
		m.Headers = nil
		return m, nil
	case "find":
		m, ok := r.models.FindModel(req.Kind, req.Provider, req.ID)
		if !ok {
			return nil, nil
		}
		m.Headers = nil
		return m, nil
	case "list", "available":
		models, err := r.models.ListModels(req.Kind, req.Provider, req.Action == "available")
		for i := range models {
			models[i].Headers = nil
		}
		return models, err
	case "configured":
		return r.models.HasConfiguredAuth(req.Provider), nil
	case "request":
		if r.waitForIO == nil {
			return nil, errors.New("model requested outside an extension callback")
		}
		return r.waitForIO(func(ctx context.Context) (any, error) { return r.models.RequestModel(ctx, req) })
	default:
		return nil, errors.New("unknown model registry operation")
	}
}
