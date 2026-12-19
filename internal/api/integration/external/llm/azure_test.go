package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/azure"
)

func TestAzureDeployment(t *testing.T) {
	t.Setenv("AZURE_OPENAI_API_VERSION", "")
	t.Setenv("AZURE_OPENAI_DEPLOYMENT_NAME_MAP", "gpt-6.2-sol=production,deepseek-v4-pro=production")
	for _, tc := range []struct{ model, api, uri, key, auth, reply string }{
		{"gpt-6.2-sol", azure.Responses, "/v1/responses?api-version=v1", "test", "", `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}}`},
		{"deepseek-v4-pro", "openai-completions", "/v1/chat/completions", "", "Bearer test", `{"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`},
	} {
		t.Run(tc.model, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.RequestURI != tc.uri || r.Header.Get("api-key") != tc.key ||
					r.Header.Get("Authorization") != tc.auth {
					t.Error("unexpected URL or credentials", r.RequestURI)
				}
				var body struct {
					Model  string
					Stream bool
				}
				if err := json.NewDecoder(r.Body).
					Decode(&body); err != nil || body.Model != "production" ||
					!body.Stream {
					t.Error(body, err)
				}
				_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", tc.reply)
			}))
			defer s.Close()
			c := Client{HTTP: s.Client(), BaseURL: s.URL + "/v1", Provider: "azure", Model: tc.model, Key: "test"}
			m, err := c.Complete(t.Context(), nil, nil, nil)
			if err != nil || m.API != tc.api || m.Model != tc.model || len(m.Content) != 1 ||
				m.Content[0].Text != "ok" {
				t.Fatal(m, err)
			}
			c.Key = ""
			if _, err := c.Complete(t.Context(), nil, nil, nil); err == nil {
				t.Fatal("accepted missing key")
			}
		})
	}
}

func TestProviderRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("forwarded request to redirect destination")
	}))
	defer target.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	for _, provider := range []string{"azure", "google", "anthropic", "radius"} {
		c := Client{
			HTTP:         s.Client(),
			BaseURL:      s.URL,
			Provider:     provider,
			Model:        "test",
			Key:          "test",
			DisableRetry: true,
		}
		if _, err := c.Complete(t.Context(), nil, nil, nil); err == nil || c.HTTP.CheckRedirect != nil {
			t.Fatal(provider, err)
		}
	}
}
