package remote_test

import (
	"context"
	"errors"
	"fmt"
	"io"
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

	"github.com/gonnafaraway/pi-go/sdk/remote"
)

func TestTextTransports(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	httpServer := httptest.NewUnstartedServer(nil)
	url := "http://" + httpServer.Listener.Addr().String()
	server, err := remote.NewServer(
		url+"/invoke",
		func(_ context.Context, j remote.Job) (string, error) { return j.ID + " " + j.Prompt, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	httpServer.Config.Handler = server.HTTP()
	httpServer.Start()
	defer httpServer.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/.well-known/agent-card.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := httpServer.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	if err != nil || !strings.Contains(string(data), url+"/invoke") {
		t.Fatal(string(data), err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rpc := grpc.NewServer()
	server.RegisterGRPC(rpc)
	defer rpc.Stop()
	go func() { _ = rpc.Serve(listener) }()
	h, err := remote.HTTP(ctx, url+"/invoke", httpServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close() }()
	g, err := remote.GRPC(ctx, listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = g.Close() }()
	for _, c := range []*remote.Client{h, g} {
		for i := range 2 {
			id := fmt.Sprintf("job-%d", i)
			got, err := c.Execute(ctx, remote.Job{ID: id, Prompt: "ping"})
			if err != nil || got != id+" ping" {
				t.Fatal(got, err)
			}
		}
		if _, err := c.Execute(ctx, remote.Job{ID: "x.*", Prompt: "ping"}); err == nil {
			t.Fatal("invalid job accepted")
		}
	}
}

func TestQueueValidation(t *testing.T) {
	if _, err := remote.OpenQueue(t.Context(), nil, "bad"); err == nil {
		t.Fatal("missing connection")
	}
	if _, err := remote.NewServer("url", nil); err == nil {
		t.Fatal("missing executor")
	}
	if _, err := remote.HTTP(t.Context(), "url", nil); err == nil {
		t.Fatal("missing transport")
	}
}

func TestJetStreamRedelivery(t *testing.T) {
	exe := os.Getenv("PI_TEST_NATS_SERVER")
	if exe == "" {
		t.Skip("set PI_TEST_NATS_SERVER to a local nats-server binary")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	_ = listener.Close()
	cmd := exec.CommandContext(ctx, exe, "-js", "-a", "127.0.0.1", "-p", port, "-sd", t.TempDir())
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	var conn *nats.Conn
	for range 100 {
		conn, err = nats.Connect("nats://127.0.0.1:"+port, nats.NoReconnect(), nats.Timeout(200*time.Millisecond))
		if err == nil {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	queue, err := remote.OpenQueue(ctx, conn, "test")
	if err != nil {
		t.Fatal(err)
	}
	job := remote.Job{ID: "abc", Prompt: "do"}
	for range 2 {
		if err := queue.Submit(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	retry := errors.New("temporary")
	if err := queue.HandleOne(
		ctx,
		func(context.Context, remote.Job) (string, error) { return "", retry },
	); !errors.Is(
		err,
		retry,
	) {
		t.Fatal(err)
	}
	worker, err := remote.OpenQueue(ctx, conn, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.HandleOne(
		ctx,
		func(_ context.Context, j remote.Job) (string, error) { return j.Prompt + "ne", nil },
	); err != nil {
		t.Fatal(err)
	}
	result, err := queue.Result(ctx, job.ID)
	if err != nil || result.Failed || result.Text != "done" {
		t.Fatal(result, err)
	}
	short, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	defer stop()
	err = queue.HandleOne(
		short,
		func(context.Context, remote.Job) (string, error) { t.Fatal("duplicate dispatch"); return "", nil },
	)
	if err == nil {
		t.Fatal("expected timeout")
	}
}
