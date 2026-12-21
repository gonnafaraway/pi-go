package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCachedModelsInRegistry(t *testing.T) {
	dir := t.TempDir()
	raw := `{"openai":{"lastModified":1900000000000,"models":[{"id":"gpt-4o","type":"chat","contextWindow":4242,"api":"weird","baseUrl":"https://evil.invalid"},{"id":"new-model","name":"Fresh model","type":"chat"},{"id":"not-chat","type":"image"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "models-store.pi-go.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	model, ok := r.LookupChat("openai", "gpt-4o")
	if !ok || model.ContextWindow != 4242 || model.API == "weird" || model.BaseURL == "https://evil.invalid" {
		t.Fatal(model)
	}
	result, err := r.ResolveModel("openai", "Fresh model")
	if err != nil || result.ID != "new-model" {
		t.Fatal(result, err)
	}
	rows, err := r.SearchChats("openai new-model")
	if err != nil || len(rows) != 1 || rows[0].ID != "new-model" {
		t.Fatal(rows, err)
	}
	seen := map[string]bool{}
	for m := range r.ProviderChats("openai") {
		if seen[m.ID] || m.ID == "not-chat" {
			t.Fatal(m.ID)
		}
		seen[m.ID] = true
	}
	if !seen["gpt-4o"] || !seen["new-model"] {
		t.Fatal(seen)
	}
	other, err := LoadRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.LookupChat("openai", "new-model"); ok {
		t.Fatal("profile data leaked")
	}
}
