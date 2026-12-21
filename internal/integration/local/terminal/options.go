// Package terminal owns the platform-specific pseudo-terminal device.
package terminal

type Options struct {
	Argv       []string
	Env        map[string]string
	CWD        string
	Cols, Rows int
}
