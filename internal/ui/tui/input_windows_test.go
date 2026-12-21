package tui

import (
	"os"
	"testing"
	"unicode/utf16"
)

func TestConsoleInputSurrogatesAndRepeat(t *testing.T) {
	input := &consoleInput{File: os.Stdin}
	hi, lo := utf16.EncodeRune('🌍')
	input.appendKey(hi, 1)
	if input.pending.Len() != 0 {
		t.Fatal("emitted unpaired surrogate")
	}
	input.appendKey(lo, 1)
	input.appendKey('я', 3)
	input.appendKey(hi, 1)
	input.appendKey('!', 1)
	if got := input.pending.String(); got != "🌍яяя\uFFFD!" {
		t.Fatal(got)
	}
	cmd := new(accountCommand)
	nativeInputCommand{cmd}.SetStdin(input)
	if cmd.in != os.Stdin {
		t.Fatal("credential prompt lost terminal handle")
	}
}
