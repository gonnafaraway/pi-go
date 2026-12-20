package version

import (
	"strings"
	"testing"
)

func TestCurrent(t *testing.T) {
	before := tag
	t.Cleanup(func() { tag = before })
	tag = "v0.1.0"
	if got := Current(); got != "0.1.0" {
		t.Fatal(got)
	}
	tag = ""
	if got := Current(); got == "" || strings.HasPrefix(got, "v") {
		t.Fatal(got)
	}
}
