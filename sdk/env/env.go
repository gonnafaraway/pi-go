// Package env implements the Pi execution environment v1 framed protocol.
package env

import (
	"context"
	"io"

	"github.com/gonnafaraway/pi-go/internal/handlers/execution"
	"github.com/gonnafaraway/pi-go/internal/integration/external/ssh"
	"github.com/gonnafaraway/pi-go/internal/integration/local/filesearch"
	wire "github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

type (
	Hello                 = wire.Hello
	Connection            = wire.Connection
	Frame                 = wire.Frame
	Error                 = wire.Error
	TerminalKeep          = wire.TerminalKeep
	AttachTerminalOptions = wire.AttachTerminalOptions
	TerminalAttached      = wire.TerminalAttached
	KeptTerminal          = wire.KeptTerminal
	ListOptions           = wire.ListOptions
	Entry                 = wire.Entry
	Listing               = wire.Listing
	ProcessOptions        = wire.ProcessOptions
	Process               = wire.Process
	Remote                = wire.Remote
	LineScan              = wire.LineScan
	SearchMatch           = filesearch.SearchMatch
	SearchResults         = filesearch.SearchResults
	FileSearch            = filesearch.FileSearch
	SearchOptions         = filesearch.SearchOptions
	SSHTarget             = ssh.SSHTarget
	TerminalOptions       = wire.TerminalOptions
	TerminalForeground    = wire.TerminalForeground
	Terminal              = wire.Terminal
	Tools                 = wire.Tools
	WatchOptions          = wire.WatchOptions
	FileChange            = wire.FileChange
	Watcher               = wire.Watcher
	WatchTarget           = wire.WatchTarget
	WatchExclude          = wire.WatchExclude
)

const (
	Request  = wire.Request
	Result   = wire.Result
	Failure  = wire.Failure
	Event    = wire.Event
	Cancel   = wire.Cancel
	Ping     = wire.Ping
	MaxFrame = wire.MaxFrame
)

var ErrHostKeyChanged = ssh.ErrHostKeyChanged

func Connect(ctx context.Context, stream io.ReadWriteCloser, token string) (*Connection, error) {
	return wire.Connect(ctx, stream, token)
}

func ReadFrame(r io.Reader) (Frame, error) {
	return wire.ReadFrame(r)
}

func WriteFrame(w io.Writer, f Frame) error {
	return wire.WriteFrame(w, f)
}

// HoldTerminal is the private pi-env hold entry point. The daemon supplies
// the original request on stdin and reads one JSON startup report on stdout.
func HoldTerminal(folder, id string, in io.Reader, out io.WriteCloser) error {
	return execution.HoldTerminal(folder, id, in, out)
}

func OpenSearch(ctx context.Context, root string, opts SearchOptions) (*FileSearch, error) {
	return filesearch.OpenSearch(ctx, root, opts)
}

// Serve runs a trusted stdio file and command service. A token synchronizes the stream and
// does not authenticate peers. The caller must provide an authenticated pipe.
func Serve(ctx context.Context, in io.ReadCloser, out io.Writer, token string) error {
	return execution.Serve(ctx, in, out, token)
}

// ServeDaemon enables kept terminals when this executable also implements the hold command.
func ServeDaemon(ctx context.Context, in io.ReadCloser, out io.Writer, token string) error {
	return execution.ServeDaemon(ctx, in, out, token)
}

// NewSSH validates the target without contacting it. The first Connect or
// Tools call opens the transport. The parent context owns the remote session.
func NewSSH(ctx context.Context, target SSHTarget) (*Remote, error) {
	return wire.StartRemote(ctx, target)
}

// Start invokes a trusted executable with the supplied prefix arguments followed
// by serve --token TOKEN. The context owns the daemon's lifetime.
func Start(ctx context.Context, executable string, prefix ...string) (*Connection, error) {
	return wire.Start(ctx, executable, prefix...)
}
