// Package durable runs resumable conversations. Its storage format is specific to pi-go.
package durable

import (
	"context"
	"encoding/json"
	"time"

	tasks "github.com/gonnafaraway/pi-go/internal/api/service/durable"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/workflow"
)

type (
	TaskGraph         = tasks.TaskGraph
	TaskNode          = tasks.TaskNode
	Options           = tasks.Options
	Input             = tasks.Input
	Result            = tasks.Result
	View              = tasks.View
	Harness           = tasks.Harness
	Conversation      = tasks.Conversation
	Submission        = tasks.Submission
	SubmissionNotify  = tasks.SubmissionNotify
	SettledSubmission = tasks.SettledSubmission
	WithdrawnInput    = tasks.WithdrawnInput
	Progress          = tasks.Progress
	SignalResult      = tasks.SignalResult
	Signal[T any]     = tasks.Signal[T]
	SignalKey         = tasks.SignalKey
	Wake              = tasks.Wake
	TaskDefinition    = workflow.TaskDefinition
	TaskInput         = workflow.TaskInput
	TaskState         = workflow.TaskState
	TaskHandler       = workflow.TaskHandler
	TaskStep          = workflow.TaskStep
	ToolRecovery      = tasks.ToolRecovery
)

const (
	SignalDelivered = tasks.SignalDelivered
	SignalDuplicate = tasks.SignalDuplicate
	SignalInvalid   = tasks.SignalInvalid
	SignalClosed    = tasks.SignalClosed
	SignalNotFound  = tasks.SignalNotFound
)

var (
	ErrBusy           = tasks.ErrBusy
	ErrIdle           = tasks.ErrIdle
	ErrClosed         = tasks.ErrClosed
	ErrReadOnly       = tasks.ErrReadOnly
	ErrNotFound       = tasks.ErrNotFound
	ErrSignalExpired  = tasks.ErrSignalExpired
	ErrSignalClosed   = tasks.ErrSignalClosed
	ErrSignalInvalid  = tasks.ErrSignalInvalid
	ErrSignalConsumed = tasks.ErrSignalConsumed
	ErrSuspended      = tasks.ErrSuspended
	ErrReplayUnsafe   = tasks.ErrReplayUnsafe
)

// WaitAll returns results in argument order. Cancelling the wait leaves every
// submission running. It is safe to wait again after reopening the harness.
func WaitAll(ctx context.Context, subs ...Submission) ([]Result, error) {
	return tasks.WaitAll(ctx, subs...)
}

// WaitAny returns the first settled submission in argument order at the time
// of observation. It never cancels the other submissions.
func WaitAny(ctx context.Context, subs ...Submission) (int, Result, error) {
	return tasks.WaitAny(ctx, subs...)
}

// Open selects memory for an empty path, append-only storage for .jsonl and SQLite otherwise.
// Call Resume, Submit or Wait to start scheduling after opening.
func Open(path string, opts Options) (*Harness, error) {
	return tasks.Open(path, opts)
}

// SubmissionSettled returns the built-in signal for completed or unanswered
// inputs. Withdrawal of an input still in the queue is not a settlement.
func SubmissionSettled() Signal[SettledSubmission] {
	return tasks.SubmissionSettled()
}

// CurrentSubmission returns the leading submission in a model or tool call.
// Steering messages join that submission without changing its identity.
func CurrentSubmission(ctx context.Context) (Submission, bool) {
	return tasks.CurrentSubmission(ctx)
}

// DefineSignal creates a reusable signal. A nil validator accepts any JSON
// value representable as T. Names are shared across versions of a signal.
func DefineSignal[T any](name string, version int, validate func(T) error) (Signal[T], error) {
	return tasks.DefineSignal[T](name, version, validate)
}

// Sleep waits for the first available key in list order or an absolute
// deadline. Use a distinct, stable ID for each wait within a submission.
// Replaying that ID returns its recorded wake. Read the value with Signal.Wait.
func Sleep(ctx context.Context, id string, until time.Time, keys ...SignalKey) (Wake, error) {
	return tasks.Sleep(ctx, id, until, keys...)
}

// Suspend records the same wake as Sleep but lets the worker exit. Return
// ErrSuspended to the harness immediately. The model or replay-safe tool
// is entered again from its beginning once a signal or deadline is ready.
func Suspend(ctx context.Context, id string, until time.Time, keys ...SignalKey) (Wake, error) {
	return tasks.Suspend(ctx, id, until, keys...)
}

// SaveToolState attaches a JSON receipt to the active call. Store a stable
// operation ID before submitting an external effect when the service allows it.
func SaveToolState(ctx context.Context, data json.RawMessage) error {
	return tasks.SaveToolState(ctx, data)
}
