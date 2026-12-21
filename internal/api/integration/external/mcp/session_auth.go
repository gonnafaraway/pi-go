package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"maps"
	"slices"
)

// Read a shared credential file once per turn regardless of server count.
// Checking a legacy URL entry must not claim it or refresh it.
type credentialWatch struct {
	account account
	stamp   [sha256.Size]byte
}

func (a account) tokenStamp(entries map[string]json.RawMessage) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	raw := entries[a.key]
	if raw == nil {
		raw = entries[a.server]
	}
	if raw == nil {
		return zero, nil
	}
	state, err := a.decode(raw)
	if err != nil {
		return zero, err
	}
	if state.Tokens.Access == "" {
		return zero, nil
	}
	data, err := json.Marshal(state.Tokens)
	if err != nil {
		return zero, err
	}
	return sha256.Sum256(data), nil
}

func (s *Session) watchCredentials(specs map[string]config) {
	var entries map[string]json.RawMessage
	for name, c := range specs {
		delete(s.credentials, name)
		if c.auth.Token == nil || c.Enabled != nil && !*c.Enabled || s.failures[name] == "error" {
			continue
		}
		a, err := newAccount(s.dir, name, c)
		if err != nil {
			continue
		}
		if entries == nil {
			entries, err = a.read()
			if err != nil {
				return
			}
		}
		stamp, err := a.tokenStamp(entries)
		if err != nil {
			continue
		}
		if s.credentials == nil {
			s.credentials = make(map[string]credentialWatch)
		}
		s.credentials[name] = credentialWatch{account: a, stamp: stamp}
	}
}

// SyncCredentials runs between turns. A sign-out or rejected replacement
// token can remove tools even when reconnecting returns an error.
func (s *Session) SyncCredentials(ctx context.Context) bool {
	if len(s.credentials) == 0 || ctx.Err() != nil {
		return false
	}
	names := slices.Sorted(maps.Keys(s.credentials))
	entries, err := s.credentials[names[0]].account.read()
	if err != nil {
		return false
	}
	changed := false
	for _, name := range names {
		if ctx.Err() != nil {
			break
		}
		watch := s.credentials[name]
		stamp, err := watch.account.tokenStamp(entries)
		if err != nil || stamp == watch.stamp {
			continue
		}
		connected := s.failures[name] == ""
		if err := s.reconnect(ctx, name, s.specs[name]); err == nil || connected && s.failures[name] != "" {
			changed = true
		}
	}
	return changed
}
