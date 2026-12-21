package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVertexCredentialRoutes(t *testing.T) {
	var r Registry
	path := filepath.Join(t.TempDir(), "vertex.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
	t.Setenv("GOOGLE_CLOUD_PROJECT", "project1")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "us-central1")
	for _, key := range []string{"", "gcp-vertex-credentials", "<ADC>"} {
		t.Setenv("GOOGLE_CLOUD_API_KEY", key)
		e, err := r.Resolve("google-vertex", "", "")
		if err != nil || e.Key != "" || e.Token == nil ||
			e.URL != "https://us-central1-aiplatform.googleapis.com/v1/projects/project1/locations/us-central1" ||
			!r.Authenticated("google-vertex") {
			t.Fatal(e.URL, err)
		}
	}
	t.Setenv("GOOGLE_CLOUD_LOCATION", "global")
	e, err := r.Resolve("google-vertex", "", "")
	if err != nil || e.URL != "https://aiplatform.googleapis.com/v1/projects/project1/locations/global" {
		t.Fatal(e.URL, err)
	}
	t.Setenv("GOOGLE_CLOUD_LOCATION", "invalid.example/")
	if r.Authenticated("google-vertex") {
		t.Fatal("invalid location accepted")
	}
	t.Setenv("GOOGLE_CLOUD_API_KEY", "test")
	e, err = r.Resolve("google-vertex", "", "")
	if err != nil || e.URL != vertexRoot || e.Key != "test" || e.Token != nil {
		t.Fatal(e.URL, err)
	}
	r.Custom = map[string]CustomProvider{"google-vertex": {BaseURL: "https://custom.invalid/v1"}}
	e, err = r.Resolve("google-vertex", "", "")
	if err != nil || e.Key != "" || e.Token != nil {
		t.Fatal("credentials crossed endpoints", err)
	}
}
