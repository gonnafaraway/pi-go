// Package execution defines errors shared by the execution protocol and local tools.
package execution

type Error struct {
	SpillPath string `json:"spillPath,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Path      string `json:"path,omitempty"`
	Syscall   string `json:"syscall,omitempty"`
	Lost      bool   `json:"lost,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
