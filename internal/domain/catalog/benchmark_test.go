package catalog

import "testing"

func BenchmarkCatalogSearch(b *testing.B) {
	for b.Loop() {
		matches, err := Search("chat", "google gemini flash")
		if err != nil || len(matches) == 0 {
			b.Fatal("search failed", err)
		}
	}
}
