package chord

import "encoding/json"

type SessionSummary struct {
	ID         string          `json:"id"`
	Head       int64           `json:"head"`
	Meta       json.RawMessage `json:"meta,omitempty"`
	HeadDevice string          `json:"headDevice,omitempty"`
	HeadAt     int64           `json:"headAt,omitempty"`
}
