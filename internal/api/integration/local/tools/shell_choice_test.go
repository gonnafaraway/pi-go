package tools

import (
	"runtime"
	"strings"
	"testing"
)

func TestEnabledShell(t *testing.T) {
	readonly, err := New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readonly.Shell(t.Context(), "echo disabled"); err == nil {
		t.Fatal("disabled shell ran")
	}
	name, command := "bash", "printf pi-shell"
	if runtime.GOOS == "windows" {
		name, command = "powershell", "Write-Output pi-shell"
	}
	set, err := New("read,"+name, "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := set.Shell(t.Context(), command)
	if err != nil || strings.TrimSpace(result.Output) != "pi-shell" {
		t.Fatal(result, err)
	}
}
