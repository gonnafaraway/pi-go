//go:build livebench

package acceptance_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/sdk/remote"
)

// No account, external listener, user profile or model-selected command is involved.
func liveClient(port int) llm.Client {
	name := "qwen3-0.6b"
	if port == 19162 {
		name = "qwen3-1.7b"
	}
	return llm.Client{
		Model: name, Provider: "bench", API: "openai-completions",
		BaseURL: fmt.Sprintf("http://127.0.0.1:%d/v1", port), HTTP: &http.Client{Timeout: 45 * time.Second},
		System: "Return only the requested text. No markdown or explanation.",
	}
}

func generate(ctx context.Context, c llm.Client, prompt string) (string, error) {
	answer, err := c.Complete(ctx, []agent.Message{{Role: "user", Content: agent.Text(prompt)}}, nil, nil)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, block := range answer.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	if text.Len() == 0 {
		return "", fmt.Errorf("empty model output")
	}
	return strings.TrimSpace(text.String()), nil
}

func loopback(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func liveQueue(t *testing.T) *remote.Queue {
	t.Helper()
	server := os.Getenv("PI_TEST_NATS_SERVER")
	if server == "" {
		t.Fatal("set PI_TEST_NATS_SERVER to the nats-server executable")
	}
	listener := loopback(t)
	addr := listener.Addr().String()
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	_ = listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, server, "-js", "-a", "127.0.0.1", "-p", port, "-sd", t.TempDir())
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	for range 100 {
		nc, err := nats.Connect("nats://"+addr, nats.NoReconnect(), nats.Timeout(250*time.Millisecond))
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		t.Cleanup(nc.Close)
		q, err := remote.OpenQueue(t.Context(), nc, "live")
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	t.Fatal("NATS startup timed out")
	return nil
}

func TestLiveWorkers(t *testing.T) {
	q := liveQueue(t)
	for _, port := range []int{19161, 19162} {
		c := liveClient(port)
		t.Run(c.Model, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			run := func(ctx context.Context, j remote.Job) (string, error) { return generate(ctx, c, j.Prompt) }
			web := httptest.NewUnstartedServer(nil)
			url := "http://" + web.Listener.Addr().String() + "/invoke"
			server, err := remote.NewServer(url, run)
			if err != nil {
				t.Fatal(err)
			}
			web.Config.Handler = server.HTTP()
			web.Start()
			defer web.Close()
			httpClient, err := remote.HTTP(ctx, url, web.Client())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = httpClient.Close() }()
			l := loopback(t)
			rpc := grpc.NewServer()
			server.RegisterGRPC(rpc)
			defer rpc.Stop()
			go func() { _ = rpc.Serve(l) }()
			grpcClient, err := remote.GRPC(
				ctx,
				l.Addr().String(),
				grpc.WithTransportCredentials(insecure.NewCredentials()),
			)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = grpcClient.Close() }()
			queued := func(ctx context.Context, j remote.Job) (string, error) {
				if err := q.Submit(ctx, j); err != nil {
					return "", err
				}
				if err := q.HandleOne(ctx, run); err != nil {
					return "", err
				}
				result, err := q.Result(ctx, j.ID)
				if result.Failed {
					return "", fmt.Errorf("job %s failed", j.ID)
				}
				return result.Text, err
			}
			for _, item := range []struct {
				name    string
				execute remote.Execute
			}{{"jsonrpc", httpClient.Execute}, {"grpc", grpcClient.Execute}, {"jetstream", queued}} {
				t.Run(item.name, func(t *testing.T) {
					j := remote.Job{
						ID:     fmt.Sprintf("live-%s-%d", item.name, port),
						Prompt: "Reply with just the word READY",
					}
					start := time.Now()
					text, err := item.execute(ctx, j)
					if err != nil || text != "READY" {
						t.Fatalf("answer %q, err %v", text, err)
					}
					t.Logf("verified live reply in %d ms", time.Since(start).Milliseconds())
				})
			}
		})
	}
}
