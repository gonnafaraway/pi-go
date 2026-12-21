package coding

import (
	"context"
	"io"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

// Factory binds the process-wide dependencies. Each Open receives its own runtime.
type Factory struct {
	NewClient func(config.InferenceSettings) *llm.Client
	OpenLog   func(context.Context, session.Selector) (*session.Log, error)
}

type Session struct {
	*Conversation
	Runtime *Runtime
	Log     *session.Log
	Client  *llm.Client
	Close   func()
}

// Open reuses an existing journal when a workspace owns its lifetime.
func (f Factory) Open(
	ctx context.Context,
	startup *Startup,
	o config.Options,
	stderr io.Writer,
	interactive bool,
	log *session.Log,
	shared *llm.CodexSession,
) (*Session, error) {
	runtime, err := startup.Prepare(ctx, o, stderr, interactive)
	if err != nil {
		return nil, err
	}
	stop := runtime.StartBackground()
	o = runtime.Options()
	client := f.NewClient(o.Inference())
	if shared != nil {
		client.Socket = shared
	}
	closeSession := sync.OnceFunc(func() {
		if shared == nil {
			client.Socket.Close()
		}
		stop()
		runtime.Close()
	})
	if log == nil {
		log, err = f.OpenLog(ctx, session.Selector{
			Dir: o.Dir, Session: o.Session, SessionID: o.SessionID, Fork: o.Fork, Name: o.Name,
			Resume: o.Resume, Continue: o.Continue, NoSession: o.NoSession, Interactive: interactive,
		})
		if err != nil {
			closeSession()
			return nil, err
		}
	}
	conversation, err := runtime.NewConversation(client, log)
	if err != nil {
		closeSession()
		return nil, err
	}
	return &Session{Conversation: conversation, Runtime: runtime, Log: log, Client: client, Close: closeSession}, nil
}
