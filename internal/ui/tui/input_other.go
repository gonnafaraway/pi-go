//go:build !windows

package tui

import "io"

func terminalInput(in io.Reader) (io.Reader, func()) { return in, func() {} }
