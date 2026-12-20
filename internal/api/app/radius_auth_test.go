package app

import (
	"io"
	"testing"
)

func TestRadiusAuthFlags(t *testing.T) {
	for _, flags := range [][]string{{"radius", "--device-code", "--no-browser"}, {"--manual-code", "radius"}} {
		if _, err := parseAuthOptions("login", flags, io.Discard); err != nil {
			t.Error(err)
		}
	}
	for _, flags := range [][]string{{"radius", "--manual-code", "--device-code"}, {"radius", "--device-code", "--api-key"}, {"xai", "--device-code"}} {
		if _, err := parseAuthOptions("login", flags, io.Discard); err == nil {
			t.Error("accepted incompatible flags", flags)
		}
	}
}
