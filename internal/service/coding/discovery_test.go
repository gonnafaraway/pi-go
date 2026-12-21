package coding

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
)

func TestExtensionTrustBoundary(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	for _, root := range []string{dir, ".pi"} {
		folder := filepath.Join(root, "extensions")
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "demo.ts"), []byte("export default ()=>{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"--no-approve"}, 1}, {[]string{"--approve"}, 2}, {[]string{"--approve", "-ne"}, 0}, {[]string{"--no-approve", "-ne", "-e", "./.pi/extensions/demo.ts"}, 1},
	} {
		o, err := config.Parse(append([]string{"--agent-dir", dir, "--provider", "ollama"}, tc.args...), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err = loadPackages(t.Context(), &o, io.Discard); err != nil || len(o.Extensions) != tc.want {
			t.Fatal(tc.args, err, o.Extensions)
		}
	}
}
