package tools

import (
	"strings"
	"testing"
)

func TestShellStreamSplitUTF8(t *testing.T) {
	const text = "готово 🌍\n"
	var got strings.Builder
	var out shellOutput
	w := out.stream(func(delta string) { got.WriteString(delta) })
	for _, b := range []byte(text) {
		if _, err := w.Write([]byte{b}); err != nil {
			t.Fatal(err)
		}
	}
	if got.String() != text {
		t.Fatal("no live output", got.String())
	}
	if _, err := w.Write([]byte{0xe2}); err != nil {
		t.Fatal(err)
	}
	out.close()
	if got.String() != text+"�" || got.String() != out.String() {
		t.Fatal(got.String(), out.String())
	}
}
