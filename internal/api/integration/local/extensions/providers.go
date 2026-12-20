package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

type CatalogStore interface {
	Published(ids []string) (map[string]json.RawMessage, error)
	Publish(ctx context.Context, id string, previous, next json.RawMessage) (bool, error)
}

func (r *runtime) registrations(ctx context.Context, online bool, store CatalogStore) ([]catalog.Registration, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if online {
		fetch := func(base, endpoint, headers string) string {
			status, body, err := getCatalog(ctx, base, endpoint, headers)
			if err != nil {
				return `{"error":"model catalog fetch failed"}`
			}
			data, _ := json.Marshal(object{"status": status, "body": body})
			return string(data)
		}
		if err := r.vm.Set("__piModelFetch", fetch); err != nil {
			return nil, err
		}
		defer func() { _ = r.vm.GlobalObject().Delete("__piModelFetch") }()
	}
	stored := make(map[string]json.RawMessage)
	if store != nil && len(r.catalogs) > 0 {
		var err error
		stored, err = store.Published(r.catalogs)
		if err != nil {
			return nil, err
		}
		publish := func(id, raw string) (bool, error) {
			if !slices.Contains(r.catalogs, id) || ctx.Err() != nil {
				return false, ctx.Err()
			}
			next := json.RawMessage(raw)
			ok, err := store.Publish(ctx, id, stored[id], next)
			if ok {
				if raw == "null" {
					delete(stored, id)
				} else {
					stored[id] = next
				}
			}
			return ok, err
		}
		if err := r.vm.Set("__piPublishCatalog", publish); err != nil {
			return nil, err
		}
		defer func() { _ = r.vm.GlobalObject().Delete("__piPublishCatalog") }()
	}
	var entries []catalog.Registration
	_, err := r.call(ctx, object{"type": "providers", "allowNetwork": online, "stored": stored}, &entries)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return entries, err
}

// Catalog requests use only explicitly supplied headers. Never forward a
// provider's credentials across redirects or merge in saved account secrets.
func getCatalog(ctx context.Context, base, endpoint, headers string) (int, string, error) {
	origin, err := url.Parse(base)
	if err != nil || origin.Hostname() == "" || origin.User != nil ||
		(origin.Scheme != "https" && origin.Scheme != "http") {
		return 0, "", errors.New("invalid model catalog origin")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil || req.URL.User != nil || req.URL.Scheme != origin.Scheme ||
		!strings.EqualFold(req.URL.Host, origin.Host) {
		return 0, "", errors.New("model catalog must use the provider origin")
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(headers), &fields); err != nil {
		return 0, "", err
	}
	for key, value := range fields {
		req.Header.Set(key, value)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return 0, "", err
	}
	if len(body) > limit {
		return 0, "", fmt.Errorf("model catalog exceeds %d bytes", limit)
	}
	return resp.StatusCode, string(body), nil
}
