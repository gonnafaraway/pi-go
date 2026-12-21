// Package oauth implements Pi-compatible credential storage and OAuth exchanges.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/gofrs/flock"
)

type Credential struct {
	ClientID  string           `json:"clientId,omitempty"`
	Scopes    []string         `json:"scopes,omitempty"`
	Gateway   string           `json:"gateway,omitempty"`
	Scope     string           `json:"scope,omitempty"`
	DPoPKey   *json.RawMessage `json:"dpopKey,omitempty"`
	DPoPNonce string           `json:"dpopNonce,omitempty"`
	Type      string           `json:"type"`
	Key       string           `json:"key,omitempty"`
	Access    string           `json:"access,omitempty"`
	Refresh   string           `json:"refresh,omitempty"`
	Expires   int64            `json:"expires,omitempty"`
}

type Store struct {
	DeviceID      string
	DeviceCode    bool
	RadiusGateway string
	OpenURL       func(string) error
	ManualCode    func() (string, error)
	Dir           string
	client        *client
}

func (s Store) read() (map[string]json.RawMessage, error) {
	entries := make(map[string]json.RawMessage)
	raw, err := os.ReadFile(filepath.Join(s.Dir, "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return nil, errors.New("invalid auth.json")
	}
	return entries, nil
}

func (s Store) Get(provider string) (Credential, error) {
	entries, err := s.read()
	if err != nil {
		return Credential{}, err
	}
	return decode(entries[provider])
}

func decode(raw json.RawMessage) (Credential, error) {
	var c Credential
	if raw != nil && json.Unmarshal(raw, &c) != nil {
		return c, errors.New("invalid provider credential")
	}
	return c, nil
}

// Re-read under the lock to keep unrelated provider fields and rotated tokens.
func (s Store) update(ctx context.Context, provider string, change func(Credential) (Credential, error)) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, "auth.json")
	lock := flock.New(path + ".pi-go.lock")
	defer func() { _ = lock.Close() }()
	wait, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(wait, 50*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("auth.json is busy")
	}
	entries, err := s.read()
	if err != nil {
		return err
	}
	old, err := decode(entries[provider])
	if err != nil {
		return err
	}
	next, err := change(old)
	if err != nil || reflect.DeepEqual(next, old) {
		return err
	}
	if next.Type == "" {
		delete(entries, provider)
	} else {
		raw, err := json.Marshal(next)
		if err != nil {
			return err
		}
		entries[provider] = raw
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(s.Dir, ".auth-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.Write(append(data, '\n'))
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s Store) Save(ctx context.Context, provider string, c Credential) error {
	if provider == "radius" && c.Type == "api_key" && c.Gateway == "" {
		gateway, err := RadiusOrigin()
		if err != nil {
			return err
		}
		c.Gateway = gateway
	}
	return s.update(ctx, provider, func(Credential) (Credential, error) { return c, nil })
}

func (s Store) Token(ctx context.Context, provider string, minimum time.Duration, refresh bool) (string, error) {
	c, err := s.Get(provider)
	if err != nil {
		return "", err
	}
	if provider == "radius" {
		if s.RadiusGateway == "" {
			s.RadiusGateway, err = RadiusOrigin()
			if err != nil {
				return "", err
			}
		}
		if err := c.CheckRadiusOrigin(s.RadiusGateway); err != nil {
			return "", err
		}
	}
	if provider == "google-ai-ultra" && refresh && c.DPoPKey != nil {
		minimum = max(minimum, 5*time.Minute)
	}
	usable := func(v Credential) bool {
		return v.Type == "oauth" && v.Access != "" && v.Expires > time.Now().Add(minimum).UnixMilli()
	}
	if usable(c) {
		return c.Access, nil
	}
	if !refresh || !SupportsLogin(provider) || provider == "openrouter" {
		return "", errors.New("no usable OAuth credential")
	}
	var access string
	err = s.update(ctx, provider, func(current Credential) (Credential, error) {
		if provider == "radius" {
			if err := current.CheckRadiusOrigin(s.RadiusGateway); err != nil {
				return current, err
			}
		}
		if usable(current) {
			access = current.Access
			return current, nil
		}
		if current.Type != "oauth" || current.Refresh == "" {
			return current, errors.New("login required")
		}
		var next Credential
		var err error
		switch provider {
		case "radius":
			next, err = s.transport().radiusToken(ctx, s.RadiusGateway, url.Values{
				"client_id": {radiusClient}, "grant_type": {"refresh_token"}, "refresh_token": {current.Refresh},
			})
		case "xai":
			next, err = s.transport().refreshXAI(ctx, current.Refresh)
		case "meta":
			next, err = s.transport().metaKey(ctx, current.Refresh)
		case "google-ai-ultra":
			next, err = s.transport().refreshUltra(ctx, current)
		case "anthropic":
			next, err = s.transport().anthropicToken(ctx, map[string]string{
				"grant_type":    "refresh_token",
				"refresh_token": current.Refresh,
			})
		case "openai":
			next, err = s.transport().chatGPTToken(ctx, current.ClientID, url.Values{
				"grant_type": {"refresh_token"}, "refresh_token": {current.Refresh},
			})
		case "openai-codex":
			next, err = s.transport().
				codexToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {current.Refresh}})
		case "github-copilot":
			next, err = s.transport().copilotToken(ctx, current.Refresh)
		case "kimi-coding":
			next, err = s.transport().refresh(ctx, current.Refresh)
		default:
			return current, errors.New("unsupported OAuth refresh")
		}
		if err != nil {
			return current, err
		}
		access = next.Access
		return next, nil
	})
	if err != nil {
		return "", err
	}
	saved, err := s.Get(provider)
	if err != nil {
		return "", err
	}
	if !usable(saved) || access != saved.Access {
		return "", errors.New("insufficient remaining OAuth lifetime")
	}
	return access, nil
}
