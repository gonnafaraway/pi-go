package preferences

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// DeviceID returns the stable installation identifier from the global profile.
// Read and create under one lock so concurrent sign-ins use the same value.
func DeviceID(ctx context.Context, dir string) (string, error) {
	var id string
	err := update(ctx, dir, func(root document) (bool, error) {
		if raw, found := root["deviceId"]; found {
			if err := json.Unmarshal(raw, &id); err != nil {
				return false, errors.New("invalid deviceId in settings.json")
			}
			if id != "" {
				parsed, err := uuid.Parse(id)
				if err != nil || !strings.EqualFold(parsed.String(), id) {
					return false, errors.New("expected a UUID in settings.json deviceId")
				}
				id = parsed.String()
				return false, nil
			}
		}
		id = uuid.NewString()
		return true, root.set("deviceId", id)
	})
	return id, err
}
