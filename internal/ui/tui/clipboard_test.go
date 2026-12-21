package tui

import (
	"strings"
	"testing"
)

func TestRemoteClipboard(t *testing.T) {
	t.Setenv("PI_CLIPBOARD_OSC52", "1")
	s := &screen{}
	if s.copyText(strings.Repeat("x", 75000)) == nil {
		t.Fatal(s.status)
	}
	for _, value := range []string{"a\x00b", strings.Repeat("x", 75001)} {
		if s.copyText(value) != nil {
			t.Fatal("accepted invalid payload")
		}
	}
}
