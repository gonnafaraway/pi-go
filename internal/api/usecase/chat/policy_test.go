package chat_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestRetryEvents(t *testing.T) {
	var n atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) < 3 {
			w.Header().Set("Retry-After-Ms", "2")
			http.Error(w, "busy", http.StatusTooManyRequests)
			return
		}
		_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done"}}]}`)
		_, _ = fmt.Fprintln(w, "data: [DONE]")
	}))
	defer server.Close()
	client := llm.Client{
		Provider: "local",
		HTTP:     server.Client(),
		BaseURL:  server.URL,
		Policy:   &llm.RetryPolicy{MaxRetries: 2, BaseDelay: time.Millisecond, MaxAgentDelay: time.Second},
	}
	c := chat.New(&client, new(sequence), new(session.Log), nil)
	var starts, ends int
	err := c.Prompt(t.Context(), "once", func(e agent.Event) {
		switch e.Type {
		case "auto_retry_start":
			starts++
			if e.Attempt != starts || e.DelayMS != 2 || e.MaxAttempts != 2 {
				t.Error(e)
			}
		case "auto_retry_end":
			ends++
			if e.Success == nil || !*e.Success || e.Attempt != 2 {
				t.Error(e)
			}
		}
	})
	if err != nil || n.Load() != 3 || starts != 2 || ends != 1 || len(c.History()) != 2 {
		t.Fatal(err, n.Load(), starts, ends)
	}
}
