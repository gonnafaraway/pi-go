// Package durable runs resumable conversations. Its storage format is specific to pi-go.
package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/telemetry"
	store "github.com/gonnafaraway/pi-go/internal/api/repository/checkpoint"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/workflow"
)

var (
	ErrBusy     = store.ErrBusy
	ErrIdle     = errors.New("conversation idle")
	ErrClosed   = errors.New("harness closed")
	ErrReadOnly = errors.New("read-only harness")
	ErrNotFound = errors.New("conversation or submission not found")
)

type Options struct {
	OnProgress   func(Progress)
	Tasks        []workflow.TaskDefinition
	Telemetry    telemetry.Adapter
	Model        chat.Model
	Tools        chat.Tools
	ReadOnly     bool
	RestartLimit int
	TurnLimit    int
	ReplaySafe   func(string) bool
	RecoverTools map[string]ToolRecovery
}

type Input struct {
	Task       *workflow.TaskInput `json:",omitempty"`
	Carrier    telemetry.Carrier
	Text       string
	Images     []agent.Block
	RequestID  string
	WhenBusy   string
	RejectIdle bool
	Notify     *SubmissionNotify `json:",omitempty"`
	// AbandonOnRestart ends this work when a later harness first schedules.
	// Steering messages already admitted into a turn share that turn's lifetime.
	AbandonOnRestart bool `json:",omitempty"`
}

type Result struct {
	Output json.RawMessage `json:",omitempty"`
	ID     string
	Status string
	Reason string
	Answer *agent.Message
}

type View struct {
	ContextStart    int
	ID              string
	Parent          string
	ProviderSession string
	Revision        uint64
	Updated         int64
	Messages        []agent.Message
	Documents       map[string]json.RawMessage
	Results         map[string]Result
	Usage           agent.Usage
}

type request struct {
	ID    string
	Input Input
}
type checkpoint struct {
	ToolState   json.RawMessage `json:",omitempty"`
	AbortReason string          `json:",omitempty"`
	Task        *taskRecord     `json:",omitempty"`
	Trace       telemetry.Carrier
	Format      int
	View
	Sleep            *sleepState                 `json:",omitempty"`
	Wakes            map[string]Wake             `json:",omitempty"`
	Owned            []childLink                 `json:",omitempty"`
	Outcome          *Result                     `json:",omitempty"`
	AbandonOnRestart bool                        `json:",omitempty"`
	Aborting         bool                        `json:",omitempty"`
	Notify           map[string]SubmissionNotify `json:",omitempty"`
	settlements      []settlement
	Signals          map[string]map[string]signalMemo `json:",omitempty"`
	Queue            []request
	Active           []string
	Pending          []agent.Block
	Phase            string
	Attempts         int
	Turns            int
}

type Harness struct {
	tasks           map[string]workflow.TaskDefinition
	runner          chat.ToolRunner
	mu              sync.Mutex
	storage         store.Store
	options         Options
	rows            map[string][]byte
	running         map[string]context.CancelFunc
	parked          map[string]*time.Timer
	changed         chan struct{}
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	failed          error
	closed          bool
	recoveryPending bool
}

type Conversation struct {
	h  *Harness
	id string
}
type Submission struct {
	conversation Conversation
	id           string
}

func (c Conversation) ID() string { return c.id }
func (s Submission) ID() string   { return s.id }

// Open selects memory for an empty path, append-only storage for .jsonl and SQLite otherwise.
// Call Resume, Submit or Wait to start scheduling after opening.
func Open(path string, opts Options) (*Harness, error) {
	if opts.TurnLimit <= 0 {
		opts.TurnLimit = 64
	}
	if opts.RestartLimit <= 0 {
		opts.RestartLimit = 3
	}
	opts.RecoverTools = maps.Clone(opts.RecoverTools)
	tasks, err := workflow.Registry(opts.Tasks)
	if err != nil {
		return nil, err
	}
	storage, err := store.Open(path, opts.ReadOnly)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(telemetry.WithAdapter(context.Background(), opts.Telemetry))
	h := &Harness{
		storage: storage,
		tasks:   tasks,
		options: opts,
		ctx:     ctx,
		cancel:  cancel,
		changed: make(chan struct{}),
		running: map[string]context.CancelFunc{},
		parked:  map[string]*time.Timer{},
	}
	h.rows, err = storage.Load()
	if err != nil {
		_ = h.Close()
		return nil, err
	}
	h.recoveryPending = len(h.rows) != 0 && !opts.ReadOnly
	if _, exists := h.rows["root"]; !exists && !opts.ReadOnly {
		if err = h.create("root", "", nil, 0); err != nil {
			_ = h.Close()
			return nil, err
		}
	}
	return h, nil
}
func (h *Harness) notify() { close(h.changed); h.changed = make(chan struct{}) }
func (h *Harness) Close() error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	h.stopTimers()
	h.cancel()
	h.notify()
	h.mu.Unlock()
	h.wg.Wait()
	err := h.storage.Close()
	return errors.Join(err, h.failed)
}

func (h *Harness) read(id string) (*checkpoint, error) {
	if h.closed {
		return nil, ErrClosed
	}
	if h.failed != nil {
		return nil, h.failed
	}
	if h.options.ReadOnly {
		rows, err := h.storage.Load()
		if err != nil {
			return nil, err
		}
		h.rows = rows
	}
	raw, ok := h.rows[id]
	if !ok {
		return nil, ErrNotFound
	}
	var c checkpoint
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.ContextStart < 0 || c.ContextStart > len(c.Messages) || c.Format != 1 || c.ID != id || c.Results == nil ||
		c.Documents == nil || ((c.Outcome != nil || c.Aborting || c.Sleep != nil || c.Task != nil) && len(c.Active) == 0) {
		return nil, errors.New("invalid conversation checkpoint")
	}
	return &c, nil
}

func newCheckpoint(id, parent string, history []agent.Message, start int) (*checkpoint, error) {
	identity, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	state := &checkpoint{
		Format: 1,
		View: View{
			ContextStart:    start,
			ID:              id,
			Parent:          parent,
			ProviderSession: identity.String(),
			Messages:        history,
			Documents:       map[string]json.RawMessage{},
			Results:         map[string]Result{},
		},
	}
	return state, nil
}

func (h *Harness) create(id, parent string, history []agent.Message, start int) error {
	state, err := newCheckpoint(id, parent, history, start)
	if err != nil {
		return err
	}
	return h.commit(state)
}
func (h *Harness) Root() Conversation                  { return h.Conversation("root") }
func (h *Harness) Conversation(id string) Conversation { return Conversation{h, id} }
func (c Conversation) Submission(id string) Submission { return Submission{c, id} }
func (c Conversation) View() (View, error) {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.read(c.id)
	if err != nil {
		return View{}, err
	}
	return state.View, nil
}

// Watch waits for a new committed revision. Cancelling Watch never cancels generation.
func (c Conversation) Watch(ctx context.Context, after uint64) (View, error) {
	h := c.h
	for {
		h.mu.Lock()
		state, err := h.read(c.id)
		changed := h.changed
		h.mu.Unlock()
		if err != nil {
			return View{}, err
		}
		if state.Revision > after {
			return state.View, nil
		}
		var poll <-chan time.Time
		if h.options.ReadOnly {
			poll = time.After(100 * time.Millisecond)
		}
		select {
		case <-poll:
		case <-changed:
		case <-ctx.Done():
			return View{}, ctx.Err()
		}
	}
}

func (h *Harness) Conversations() ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	if h.options.ReadOnly {
		rows, err := h.storage.Load()
		if err != nil {
			return nil, err
		}
		h.rows = rows
	}
	return slices.Sorted(maps.Keys(h.rows)), nil
}

// Reset starts a fresh model context without deleting messages or application documents.
func (c Conversation) Reset() error {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.read(c.id)
	if err != nil {
		return err
	}
	if len(state.Active)+len(state.Queue) != 0 {
		return ErrBusy
	}
	state.ContextStart = len(state.Messages)
	return h.commit(state)
}

func (c Conversation) Fork(count int) (Conversation, error) {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	state, err := h.read(c.id)
	if err != nil {
		return Conversation{}, err
	}
	if count < 0 || count > len(state.Messages) {
		return Conversation{}, errors.New("invalid fork boundary")
	}
	if count < len(state.Messages) && state.Messages[count].Role == "toolResult" ||
		count == len(state.Messages) && len(state.Pending) > 0 {
		return Conversation{}, errors.New("fork would split a tool group")
	}
	id := uuid.NewString()
	return h.Conversation(id), h.create(id, c.id, state.Messages[:count], min(count, state.ContextStart))
}

// Commit runs a document transaction on an isolated snapshot. Callbacks must not re-enter the harness.
func (c Conversation) Commit(fn func(map[string]json.RawMessage) error) error {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.options.ReadOnly {
		return ErrReadOnly
	}
	state, err := h.read(c.id)
	if err != nil {
		return err
	}
	if err = fn(state.Documents); err != nil {
		return err
	}
	return h.commit(state)
}

func (c Conversation) Submit(input Input) (Submission, error) {
	return c.traceSubmission(input, c.submit)
}

func (c Conversation) traceSubmission(
	input Input,
	send func(Input) (Submission, error),
) (submission Submission, err error) {
	ctx := telemetry.Extract(c.h.ctx, input.Carrier)
	err = telemetry.Trace(
		ctx,
		telemetry.Options{
			Name:       "pi.durable.submit",
			Attributes: telemetry.Attributes{"submission.type": "input", "conversation.id": c.id},
		},
		func(ctx context.Context, span *telemetry.Span) error {
			input.Carrier = telemetry.Inject(ctx)
			var submitErr error
			submission, submitErr = send(input)
			if submitErr == nil {
				span.SetAttributes(telemetry.Attributes{"submission.id": submission.ID(), "result": "queued"})
			}
			return submitErr
		},
	)
	return submission, err
}

func (h *Harness) validateInput(input Input) error {
	if err := h.validateTask(input); err != nil {
		return err
	}
	if input.Notify != nil && !input.Notify.valid() {
		return ErrSignalInvalid
	}
	if input.Task == nil && input.Text == "" && len(input.Images) == 0 {
		return errors.New("empty submission")
	}
	if !slices.Contains([]string{"", "steer", "followUp", "reject"}, input.WhenBusy) {
		return fmt.Errorf("unknown queue mode %q", input.WhenBusy)
	}

	return nil
}

func (c Conversation) submit(input Input) (Submission, error) {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.options.ReadOnly {
		return Submission{}, ErrReadOnly
	}
	state, err := h.scheduledRead(c.id)
	if err != nil {
		return Submission{}, err
	}
	if err := h.validateInput(input); err != nil {
		return Submission{}, err
	}
	id := input.RequestID
	if id == "" {
		id = uuid.NewString()
	}
	submission := c.Submission(id)
	if _, ok := state.Results[id]; ok {
		h.start(state)
		return submission, nil
	}
	busy := len(state.Active)+len(state.Queue) > 0
	if busy && input.WhenBusy == "reject" {
		return Submission{}, ErrBusy
	}
	if !busy && input.RejectIdle {
		return Submission{}, ErrIdle
	}
	state.Results[id] = Result{ID: id, Status: "pending"}
	state.Queue = append(state.Queue, request{id, input})
	if err = h.commit(state); err != nil {
		return Submission{}, err
	}
	h.start(state)
	return submission, nil
}

func (s Submission) Wait(ctx context.Context) (Result, error) {
	h := s.conversation.h
	h.mu.Lock()
	if h.options.ReadOnly {
		h.mu.Unlock()
		return Result{}, ErrReadOnly
	}
	state, err := h.scheduledRead(s.conversation.id)
	if err == nil {
		h.start(state)
	}
	h.mu.Unlock()
	if err != nil {
		return Result{}, err
	}
	view := state.View
	for {
		result, ok := view.Results[s.id]
		if !ok {
			return Result{}, ErrNotFound
		}
		if result.Status != "pending" {
			return result, nil
		}
		view, err = s.conversation.Watch(ctx, view.Revision)
		if err != nil {
			return Result{}, err
		}
	}
}

func (h *Harness) Resume() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return ErrClosed
	}
	if h.options.ReadOnly {
		return ErrReadOnly
	}
	if err := h.prepareScheduling(); err != nil {
		return err
	}
	for id := range h.rows {
		state, err := h.read(id)
		if err != nil {
			return err
		}
		h.start(state)
	}
	return nil
}
