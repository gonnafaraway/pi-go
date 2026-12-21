// Package remote handles A2A requests. Callers own listeners, identity and access policy.
package remote

import (
	"context"
	"errors"
	"net/http"

	"github.com/a2aproject/a2a-go/a2a"
	"github.com/a2aproject/a2a-go/a2agrpc"
	"github.com/a2aproject/a2a-go/a2asrv"
	"github.com/a2aproject/a2a-go/a2asrv/eventqueue"
	"google.golang.org/grpc"

	"github.com/gonnafaraway/pi-go/internal/domain/work"
	"github.com/gonnafaraway/pi-go/internal/transport/a2atext"
)

type Server struct {
	handler a2asrv.RequestHandler
	card    *a2a.AgentCard
}
type executor struct{ run work.Execute }

// New describes a synchronous text agent. The public URL must include /invoke.
func New(endpoint string, run work.Execute) (*Server, error) {
	if endpoint == "" || run == nil {
		return nil, errors.New("expected endpoint and executor")
	}
	card := &a2a.AgentCard{
		Name:               "Pi Go",
		Description:        "Run a text task",
		Version:            "1",
		ProtocolVersion:    "0.3.0",
		URL:                endpoint,
		PreferredTransport: a2a.TransportProtocolJSONRPC,
		DefaultInputModes:  []string{"text/plain"},
		DefaultOutputModes: []string{"text/plain"},
		Skills: []a2a.AgentSkill{
			{ID: "execute", Name: "Execute", Description: "Process one text task", Tags: []string{"text"}},
		},
	}
	handler := a2asrv.NewHandler(executor{run: run}, a2asrv.WithExtendedAgentCard(card))
	return &Server{handler: handler, card: card}, nil
}

func (s *Server) HTTP() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/invoke", a2asrv.NewJSONRPCHandler(s.handler))
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(s.card))
	return mux
}

func (s *Server) RegisterGRPC(server *grpc.Server) {
	a2agrpc.NewHandler(s.handler).RegisterWith(server)
}

func (e executor) Execute(ctx context.Context, r *a2asrv.RequestContext, q eventqueue.Queue) error {
	text, err := a2atext.Text(r.Message)
	if err != nil || r.Message.Role != a2a.MessageRoleUser {
		return a2a.ErrInvalidParams
	}
	job := work.Job{ID: r.Message.ID, Prompt: text}
	if job.Validate() != nil {
		return a2a.ErrInvalidParams
	}
	result, err := e.run(ctx, job)
	if err != nil {
		return err
	}
	reply := a2a.NewMessage(a2a.MessageRoleAgent, a2a.TextPart{Text: result})
	reply.ContextID = r.ContextID
	return q.Write(ctx, reply)
}

func (executor) Cancel(context.Context, *a2asrv.RequestContext, eventqueue.Queue) error {
	return a2a.ErrTaskNotCancelable
}
