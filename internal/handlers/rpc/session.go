package rpc

import (
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

func NewState(runtime *coding.Runtime, conversation *coding.Conversation, log *session.Log, client *llm.Client) State {
	o := conversation.Options
	return State{
		ImagePolicy: o.ImagePolicy,
		Bash:        conversation.Local.StreamBash,
		AbortRetry:  client.Retry.Abort,
		Steering:    o.Steering,
		FollowUp:    o.FollowUp,
		Models:      conversation.Models,
		Commands:    runtime.Commands,
		Log:         log,
		Thinking:    o.Thinking,
		ID:          log.ID,
		Path:        log.Path,
		Provider:    o.Provider,
		Model:       o.Model,
	}
}
