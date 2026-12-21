// Package remote connects explicit text executors over A2A and JetStream.
package remote

import (
	"context"
	"net/http"

	"github.com/nats-io/nats.go"
	"google.golang.org/grpc"

	"github.com/gonnafaraway/pi-go/internal/domain/work"
	"github.com/gonnafaraway/pi-go/internal/handlers/remote"
	"github.com/gonnafaraway/pi-go/internal/integration/external/workqueue"
	"github.com/gonnafaraway/pi-go/internal/transport/a2atext"
)

type (
	Job     = work.Job
	Execute = work.Execute
	Client  = a2atext.Client
	Server  = remote.Server
	Queue   = workqueue.Queue
	Result  = workqueue.Result
)

func NewServer(endpoint string, run Execute) (*Server, error) { return remote.New(endpoint, run) }
func HTTP(ctx context.Context, endpoint string, client *http.Client) (*Client, error) {
	return a2atext.HTTP(ctx, endpoint, client)
}

func GRPC(ctx context.Context, target string, opts ...grpc.DialOption) (*Client, error) {
	return a2atext.GRPC(ctx, target, opts...)
}

func OpenQueue(ctx context.Context, conn *nats.Conn, name string) (*Queue, error) {
	return workqueue.Open(ctx, conn, name)
}
