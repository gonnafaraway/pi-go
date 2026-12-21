// Package rpc serves newline-delimited Pi commands.
package rpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type State struct {
	ImagePolicy                         *attachment.Policy
	Bash                                func(context.Context, string, func(string)) (tools.ShellResult, error)
	AbortRetry                          func()
	Steering, FollowUp                  string
	Models                              chat.ModelControl
	Commands                            func() []resources.Command
	ID, Path, Provider, Model, Thinking string
	Log                                 *session.Log
}
type request struct {
	Confirmed, Cancelled                                         bool
	Value                                                        *string
	Command                                                      string
	ExcludeFromContext                                           bool
	ModelID, Provider, Level                                     string
	CustomInstructions                                           string
	Enabled                                                      bool
	ID, Type, Message, Mode, StreamingBehavior                   string
	Name, SessionPath, ParentSession, EntryID, Since, OutputPath string
	Images                                                       []agent.Block
}
type object = map[string]any

// State transitions and output share a lock. A completed agent_end is a barrier:
// callers may immediately submit another prompt without racing the old worker.
type server struct {
	input            *commandInput
	dialogs          map[string]chan request
	inputDone        chan struct{}
	publishedEntries int
	publishedName    string
	usage            *chat.ContextUsage
	compacting       bool
	manualCompact    bool
	shell            bool
	mu               sync.Mutex
	enc              *json.Encoder
	err              error
	chat             *chat.Chat
	state            State
	history          []agent.Message
	queue            chat.Queue
	cancel           context.CancelFunc
	done             chan struct{}
	finishing        bool
}

func Serve(ctx context.Context, in io.Reader, out io.Writer, c *chat.Chat, state State) error {
	s := &server{enc: json.NewEncoder(out), chat: c, state: state, history: append([]agent.Message{}, c.History()...)}
	s.dialogs = make(map[string]chan request)
	s.inputDone = make(chan struct{})
	if state.Steering != "" {
		if err := s.queue.SetMode(false, state.Steering); err != nil {
			return err
		}
	}
	if state.FollowUp != "" {
		if err := s.queue.SetMode(true, state.FollowUp); err != nil {
			return err
		}
	}
	s.input = newCommandInput(in)
	c.StartSession(agent.WithExtensionUI(ctx, s.sessionUI), "startup", "")
	if s.err != nil {
		return s.err
	}
	s.resetEntryOffset()
	for {
		data, ok := s.input.next(ctx)
		if !ok {
			break
		}
		var req request
		err := json.Unmarshal(data, &req)
		if err == nil && req.Type == "extension_ui_response" {
			s.uiResponse(req)
			continue
		}
		s.mu.Lock()
		if s.finishing {
			done := s.done
			s.mu.Unlock()
			<-done
			s.mu.Lock()
		}
		resp := object{"type": "response", "command": req.Type, "success": true}
		if req.ID != "" {
			resp["id"] = req.ID
		}
		if err == nil && req.Type == "compact" && s.cancel == nil {
			run, cancel := context.WithCancel(ctx)
			s.usage = s.chat.ContextUsage()
			s.cancel = cancel
			s.done = make(chan struct{})
			s.compacting = true
			s.manualCompact = true
			go s.runCompaction(run, req, resp)
			s.mu.Unlock()
			continue
		}
		if err == nil && req.Type == "bash" && s.cancel == nil && s.state.Bash != nil {
			run, cancel := context.WithCancel(ctx)
			s.usage = s.chat.ContextUsage()
			s.cancel = cancel
			s.done = make(chan struct{})
			s.shell = true
			go s.runBash(run, req, resp)
			s.mu.Unlock()
			continue
		}
		if err == nil {
			var data any
			previous := s.state
			data, err = s.handle(ctx, req)
			if s.cancel == nil {
				s.publishChanges(previous)
			}
			if data != nil {
				resp["data"] = data
			}
		}
		if err != nil {
			resp["success"] = false
			resp["error"] = err.Error()
		}
		s.send(resp)
		failed := s.err != nil
		s.mu.Unlock()
		if failed || ctx.Err() != nil {
			break
		}
	}
	close(s.inputDone)
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
	return errors.Join(s.input.err, s.err, ctx.Err())
}

func (s *server) send(v any) {
	if s.err == nil {
		s.err = s.enc.Encode(v)
	}
	if s.err != nil && s.cancel != nil {
		s.cancel()
	}
}

func (s *server) handle(ctx context.Context, r request) (any, error) {
	switch r.Type {
	case "bash":
		return nil, errors.New("bash unavailable or agent busy")
	case "abort_bash":
		if s.shell {
			s.cancel()
			s.finishing = true
		}
		return nil, nil
	case "abort_retry":
		if s.state.AbortRetry != nil {
			s.state.AbortRetry()
		}
		return nil, nil
	case "get_commands":
		var commands []resources.Command
		if s.state.Commands != nil {
			commands = s.state.Commands()
		}
		if commands == nil {
			commands = []resources.Command{}
		}
		return object{"commands": commands}, nil
	case "get_available_models",
		"set_model",
		"cycle_model",
		"set_thinking_level",
		"cycle_thinking_level",
		"get_available_thinking_levels",
		"set_auto_retry":
		return s.modelCommand(r)
	case "get_state":
		steer, follow, n := s.queue.State()
		name := ""
		if s.state.Log != nil {
			name = s.publishedName
			if s.cancel == nil {
				s.state.Path = s.state.Log.Path
				s.state.ID = s.state.Log.ID
			}
		}
		var model any = object{"id": s.state.Model, "provider": s.state.Provider}
		if current, ok := s.state.Models.(interface{ CurrentModel() catalog.Model }); ok {
			model = describeModel(current.CurrentModel())
		} else if meta, ok := catalog.Lookup(s.state.Provider, s.state.Model); ok {
			model = describeModel(meta)
		}
		state := object{
			"model":                 model,
			"isStreaming":           s.cancel != nil && !s.manualCompact && !s.shell,
			"sessionId":             s.state.ID,
			"isCompacting":          s.compacting,
			"autoCompactionEnabled": s.chat.AutoCompact(),
			"thinkingLevel":         s.state.Thinking,
			"steeringMode":          steer,
			"followUpMode":          follow,
			"pendingMessageCount":   n,
			"messageCount":          len(s.history),
		}
		if name != "" {
			state["sessionName"] = name
		}
		if s.state.Path != "" {
			state["sessionFile"] = s.state.Path
		}
		return state, nil
	case "compact":
		return nil, errors.New("agent busy")
	case "set_auto_compaction":
		if s.cancel != nil {
			return nil, errors.New("agent busy")
		}
		s.chat.SetCompaction(0, r.Enabled)
		return nil, nil
	case "get_session_stats":
		return s.stats(), nil
	case "get_messages":
		return object{"messages": agent.WireMessages(s.history)}, nil
	case "get_last_assistant_text":
		if text := agent.LastAssistantText(s.history); text != "" {
			return object{"text": text}, nil
		}
		return object{}, nil
	case "clear_queue":
		removed := s.queue.Clear()
		if len(removed.Steering)+len(removed.FollowUp) > 0 {
			s.publishQueue()
		}
		return removed, nil
	case "set_steering_mode", "set_follow_up_mode":
		return nil, s.queue.SetMode(r.Type == "set_follow_up_mode", r.Mode)
	case "abort":
		if s.cancel != nil {
			s.cancel()
			s.finishing = true
		}
		return nil, nil
	case "prompt", "steer", "follow_up":
		if s.shell {
			return nil, errors.New("bash running")
		}
		for i, img := range r.Images {
			data, err := base64.StdEncoding.DecodeString(img.Data)
			if err != nil || img.Type != "image" {
				return nil, errors.New("invalid image attachment")
			}
			block, note, err := s.state.ImagePolicy.Prepare(data, img.MIMEType)
			if err != nil {
				return nil, err
			}
			r.Images[i] = block
			if note != "" {
				r.Message += "\n" + note
			}
		}
		if strings.TrimSpace(r.Message) == "" {
			return nil, errors.New("empty prompt")
		}
		if r.Type == "prompt" && s.cancel == nil {
			run, cancel := context.WithCancel(ctx)
			s.usage = s.chat.ContextUsage()
			s.cancel = cancel
			s.done = make(chan struct{})
			go s.run(run, r.Message, r.Images)
			return object{"disposition": "started"}, nil
		}
		if r.Type == "prompt" && r.StreamingBehavior != "steer" && r.StreamingBehavior != "followUp" {
			return nil, errors.New("agent busy: specify streamingBehavior steer or followUp")
		}
		follow := r.Type == "follow_up" || r.Type == "prompt" && r.StreamingBehavior == "followUp"
		if err := s.queue.AddInput(chat.Input{Text: r.Message, Images: r.Images}, follow); err != nil {
			return nil, err
		}
		s.publishQueue()
		return object{"disposition": "queued"}, nil
	default:
		return s.sessionCommand(agent.WithExtensionUI(ctx, s.sessionUI), r)
	}
}

func (s *server) run(ctx context.Context, text string, images []agent.Block) {
	ctx = agent.WithExtensionUI(ctx, s.extensionUI)
	end := agent.Event{Type: "agent_end"}
	emit := func(e agent.Event) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch e.Type {
		case "compaction_start":
			s.compacting = true
		case "compaction_end":
			s.compacting = false
			s.history = s.chat.History()
		case "message_end":
			s.history = append(s.history, *e.Message)
		case "agent_end":
			end = e
			return
		case "agent_settled":
			// Commit both terminal events together after releasing the active turn.
			return
		}
		if e.Type == "message_end" || e.Type == "compaction_end" {
			s.usage = s.chat.ContextUsage()
			s.publishEntries()
		}
		s.send(e.Wire())
	}
	next := func(idle bool) []chat.Input {
		s.mu.Lock()
		defer s.mu.Unlock()
		batch := s.queue.NextInputs(idle)
		if len(batch) > 0 {
			s.publishQueue()
		}
		if idle && len(batch) == 0 {
			s.finishing = true
		}
		return batch
	}
	err := s.chat.RunInput(ctx, chat.Input{Text: text, Images: images}, emit, next)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil && !errors.Is(err, context.Canceled) {
		s.send(object{"type": "error", "error": err.Error()})
	}
	aborted := ctx.Err() != nil
	s.cancel()
	s.cancel = nil
	s.finishing = false
	s.publishEntries()
	s.send(end.Wire())
	settled := agent.Event{Type: "agent_settled", Aborted: aborted}
	s.send(settled.Wire())
	close(s.done)
}
