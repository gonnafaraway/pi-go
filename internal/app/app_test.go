package app_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
)

func TestEntryPoint(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--version"}, "pi-go "},
		{[]string{"--help"}, "pi --desktop"},
		{[]string{"--desktop", "--help"}, "--pi NAME"},
		{[]string{"env", "--help"}, "serve --token"},
		{[]string{"evals", "--help"}, "-runs-per-variant"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out bytes.Buffer
			if err := app.Run(
				t.Context(),
				tc.args,
				nil,
				&out,
				&out,
			); err != nil ||
				!strings.Contains(out.String(), tc.want) {
				t.Fatalf("%v: %s", err, out.String())
			}
		})
	}
}

func TestInvalidModeOptions(t *testing.T) {
	for _, args := range [][]string{{"--desktop", "--dir"}, {"--desktop", "--pi", "test", "--dir", "."}, {"--desktop", "--mode", "rpc"}, {"env", "serve", "--token", ""}, {"evals", "--invalid"}} {
		if err := app.Run(t.Context(), args, nil, io.Discard, io.Discard); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
