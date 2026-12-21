package execution

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestIsolatedShell(t *testing.T) {
	t.Setenv("PI_PARENT_TEST", "hidden")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := "# " + strings.Repeat(
		"x",
		13000,
	) + "\n" + `printf '%s|%s|%s' "$PI_SET" "${PI_PARENT_TEST-unset}" "${PI_BASH_COMMAND-unset}"`
	inherit := false
	q := operation{
		commandOptions: commandOptions{
			CWD:        t.TempDir(),
			Command:    &command,
			InheritEnv: &inherit,
			Env:        map[string]string{"PI_SET": "value", "PI_BASH_COMMAND": "wrong"},
		},
	}
	var output strings.Builder
	frame := execFrame(ctx, 1, q, func(f pienv.Frame) error {
		var meta struct{ Stream string }
		if err := json.Unmarshal(f.JSON, &meta); err != nil {
			return err
		}
		if meta.Stream == "stdout" {
			output.Write(f.Data)
		}
		return nil
	})
	if frame.Type != pienv.Result || !strings.HasPrefix(output.String(), "value|unset|") {
		t.Fatal(string(frame.JSON), output.String())
	}
}
