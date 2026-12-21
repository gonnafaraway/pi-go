package a2atext

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2aclient"
	"google.golang.org/grpc"

	"github.com/gonnafaraway/pi-go/internal/domain/work"
)

type Client struct{ client *a2aclient.Client }

func HTTP(ctx context.Context, endpoint string, client *http.Client) (*Client, error) {
	if client == nil {
		return nil, errors.New("HTTP client required")
	}
	return connect(ctx, endpoint, a2a.TransportProtocolJSONRPC, a2aclient.WithJSONRPCTransport(client))
}

func GRPC(ctx context.Context, target string, opts ...grpc.DialOption) (*Client, error) {
	return connect(ctx, target, a2a.TransportProtocolGRPC, a2aclient.WithGRPCTransport(opts...))
}

func connect(
	ctx context.Context,
	url string,
	protocol a2a.TransportProtocol,
	opt a2aclient.FactoryOption,
) (*Client, error) {
	c, err := a2aclient.NewFromEndpoints(
		ctx,
		[]a2a.AgentInterface{{Transport: protocol, URL: url}},
		a2aclient.WithDefaultsDisabled(),
		opt,
	)
	if err != nil {
		return nil, err
	}
	return &Client{client: c}, nil
}
func (c *Client) Close() error { return c.client.Destroy() }
func (c *Client) Execute(ctx context.Context, job work.Job) (string, error) {
	if err := job.Validate(); err != nil {
		return "", err
	}
	m := a2a.NewMessage(a2a.MessageRoleUser, a2a.TextPart{Text: job.Prompt})
	m.ID = job.ID
	result, err := c.client.SendMessage(ctx, &a2a.MessageSendParams{Message: m})
	if err != nil {
		return "", err
	}
	reply, ok := result.(*a2a.Message)
	if !ok || reply.Role != a2a.MessageRoleAgent {
		return "", fmt.Errorf("expected synchronous agent message, got %T", result)
	}
	return Text(reply)
}
