package modelstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const refreshInterval = 4 * time.Hour

func (s *Store) Refresh(ctx context.Context, providers []string) error {
	return s.RefreshProfile(ctx, providers, RefreshOptions{})
}

// RefreshNow revalidates even fresh entries. Validators are kept so the
// server can answer with 304 instead of transferring an unchanged catalog.
func (s *Store) RefreshNow(ctx context.Context, providers []string) error {
	return s.RefreshProfile(ctx, providers, RefreshOptions{Force: true})
}

type RefreshOptions struct {
	OpenRouter RouterProfile
	Radius     RadiusProfile
	Force      bool
}

// RefreshProfile commits public and account catalogs in one transaction.
// Each authenticated request uses the credentials for its own provider.
func (s *Store) RefreshProfile(ctx context.Context, providers []string, opts RefreshOptions) error {
	if slices.Contains(providers, "radius") {
		s.ClearRadiusDefault()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.RLock()
	stored := maps.Clone(s.entries)
	s.mu.RUnlock()
	changes := make(map[string]entry)
	var mu sync.Mutex
	var failures []error
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, p := range slices.Compact(slices.Sorted(slices.Values(providers))) {
		old := stored[p]
		age := time.Since(time.UnixMilli(old.CheckedAt))
		personalize := p == "openrouter" && opts.OpenRouter.key != ""
		if p != "radius" && !opts.Force && !personalize && old.LastModified != nil && age >= 0 &&
			age < refreshInterval {
			continue
		}
		select {
		case <-ctx.Done():
			workers.Wait()
			return ctx.Err()
		case slots <- struct{}{}:
		}
		workers.Go(func() {
			defer func() { <-slots }()
			var next entry
			var err error
			if p == "radius" {
				next, err = s.fetchRadius(ctx, opts.Radius)
			} else {
				next, err = s.fetch(ctx, p, old)
				if err == nil && personalize {
					next.Account, err = s.fetchAccount(ctx, opts.OpenRouter)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", p, err))
				return
			}
			changes[p] = next
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(changes) > 0 {
		if err := s.persist(ctx, changes); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *Store) fetch(ctx context.Context, provider string, old entry) (entry, error) {
	target := s.base + "/api/models/providers/" + url.PathEscape(provider) + "?types=chat%2Cimage%2Cclassifier"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return entry{}, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(
		"User-Agent",
		fmt.Sprintf("pi/1.10.0 (%s; %s; %s) pi-go", runtime.GOOS, runtime.Version(), runtime.GOARCH),
	)
	if old.ETag != "" && len(old.Models) > 0 {
		req.Header.Set("If-None-Match", old.ETag)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return entry{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	now := time.Now().UnixMilli()
	switch resp.StatusCode {
	case http.StatusNotModified:
		if req.Header.Get("If-None-Match") == "" {
			return entry{}, errors.New("unexpected 304 without a cached model list")
		}
		old.CheckedAt = now
		return old, nil
	case http.StatusNotFound, http.StatusNotImplemented:
		return entry{CheckedAt: now, LastModified: new(int64)}, nil
	case http.StatusOK:
	default:
		return entry{}, fmt.Errorf("model catalog returned HTTP %d", resp.StatusCode)
	}
	raw, err := readLimited(resp.Body, 8<<20)
	if err != nil {
		return entry{}, err
	}
	models, err := parse(provider, raw)
	if err != nil {
		return entry{}, err
	}
	var modified int64
	if date, err := http.ParseTime(resp.Header.Get("Last-Modified")); err == nil {
		modified = date.UnixMilli()
	}
	return entry{Models: models, CheckedAt: now, LastModified: &modified, ETag: resp.Header.Get("ETag")}, nil
}

func parse(provider string, raw []byte) ([]catalog.Model, error) {
	var rows []json.RawMessage
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("empty model catalog")
	}
	if bytes.TrimSpace(raw)[0] == '{' {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		if list, ok := obj["models"]; ok {
			if err := json.Unmarshal(list, &rows); err != nil {
				return nil, err
			}
		} else {
			rows = make([]json.RawMessage, 0, len(obj))
			for _, key := range slices.Sorted(maps.Keys(obj)) {
				rows = append(rows, obj[key])
			}
		}
	} else if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, errors.New("invalid model catalog")
	}
	models := make([]catalog.Model, 0, len(rows))
	for _, row := range rows {
		var m catalog.Model
		if json.Unmarshal(row, &m) == nil {
			models = append(models, m)
		}
	}
	models = sanitize(provider, models)
	if len(rows) > 0 && len(models) == 0 {
		return nil, errors.New("no usable models in catalog")
	}
	return models, nil
}

// Remote metadata never supplies credentials, request headers or a destination.
func sanitize(provider string, models []catalog.Model) []catalog.Model {
	seen := make(map[[2]string]int)
	out := models[:0]
	for _, m := range models {
		if m.Type == "" {
			m.Type = "chat"
		}
		if m.Type != "chat" && m.Type != "classifier" && m.Type != "image" {
			continue
		}
		if strings.TrimSpace(m.ID) == "" || strings.ContainsFunc(m.ID+m.Name+m.API, unicode.IsControl) {
			continue
		}
		m.Provider = provider
		m.BaseURL = ""
		m.Headers = nil
		key := [2]string{m.Type, m.ID}
		if i, ok := seen[key]; ok {
			out[i] = m
			continue
		}
		seen[key] = len(out)
		out = append(out, m)
	}
	return out
}
