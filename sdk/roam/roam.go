// Package roam implements the local command channel for Pi Roam hosts and clients.
package roam

import (
	channel "github.com/gonnafaraway/pi-go/internal/api/integration/local/roam"
)

type (
	Protocol    = channel.Protocol
	Client      = channel.Client
	Status      = channel.Status
	ApplyStatus = channel.ApplyStatus
	FailedStart = channel.FailedStart
	Command     = channel.Command
	Server      = channel.Server
)

const (
	PiRoam   = channel.PiRoam
	LegacyP4 = channel.LegacyP4
)

var (
	ErrUnknownCommand = channel.ErrUnknownCommand
	ErrCommandFailed  = channel.ErrCommandFailed
	ErrStarting       = channel.ErrStarting
	ErrUnproven       = channel.ErrUnproven
	ErrReply          = channel.ErrReply
)

// Choose uses the last occurrence of --pi or --dir, including the equals
// form. A named profile and an explicit directory are mutually exclusive.
func Choose(args []string) (Client, error) {
	return channel.Choose(args)
}
