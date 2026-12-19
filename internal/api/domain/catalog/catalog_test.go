package catalog

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestProviderChatsPreservesOrder(t *testing.T) {
	rows, err := Search("chat", "")
	if err != nil {
		t.Fatal(err)
	}
	var offset int
	for offset < len(rows) {
		provider := rows[offset].Provider
		start := offset
		for m := range ProviderChats(provider) {
			if offset >= len(rows) || m.Provider != provider || m.ID != rows[offset].ID || m.Type != "chat" {
				t.Fatalf("unexpected model at index %d", offset)
			}
			offset++
		}
		if start == offset {
			t.Fatalf("empty list for %s", provider)
		}
	}
	for range ProviderChats("absent") {
		t.Fatal("unexpected match")
	}
}

func TestPinnedCatalog(t *testing.T) {
	if fmt.Sprintf(
		"sha256-%x",
		sha256.Sum256(bundled),
	) != "sha256-06f4aa900bf508b51715f729198d49f942a0f4e07cfb4b628bf28c00d32b371b" {
		t.Fatal("catalog differs from upstream nix/model-catalog.json")
	}
	for kind, n := range map[string]int{"chat": 1695, "classifier": 103, "image": 88} {
		rows, err := Search(kind, "")
		if err != nil || len(rows) != n {
			t.Fatalf("%s: %d %v", kind, len(rows), err)
		}
	}
	m, ok := Lookup("openai", "chat-latest")
	if !ok || m.Estimate(agent.Usage{Input: 1000000, Output: 1000000, CacheRead: 1000000}).Total != 35.5 {
		t.Fatal(m)
	}
}
