// Package a2atext defines the supported single-text-part message profile.
package a2atext

import (
	"github.com/a2aproject/a2a-go/a2a"
)

func Text(m *a2a.Message) (string, error) {
	if m == nil || len(m.Parts) != 1 {
		return "", a2a.ErrInvalidParams
	}
	switch part := m.Parts[0].(type) {
	case a2a.TextPart:
		return part.Text, nil
	case *a2a.TextPart:
		if part != nil {
			return part.Text, nil
		}
	}
	return "", a2a.ErrInvalidParams
}
