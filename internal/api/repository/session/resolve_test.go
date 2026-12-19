package session

import (
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestResolveIDsAndForkDestination(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	original, err := OpenID(ctx, dir, "work.12", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = original.Append(agent.Message{Role: "user", Content: agent.Text("test")}); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenID(ctx, dir, "work.123", false); err != nil {
		t.Fatal(err)
	}
	path, err := Resolve(ctx, dir, "work.12")
	if err != nil || path != original.Path {
		t.Fatal(path, err)
	}
	if _, err = Resolve(ctx, dir, "missing"); err == nil {
		t.Fatal("unmatched ID became a filename")
	}
	dest := t.TempDir()
	fork, err := ForkFrom(ctx, dest, original.Path, "test-a")
	if err != nil || filepath.Dir(fork.Path) != dest || len(fork.History()) != 1 {
		t.Fatal(fork, err)
	}
	if _, err = ForkFrom(ctx, dest, original.Path, "test-a"); err == nil {
		t.Fatal("duplicate fork")
	}
	path, err = Resolve(ctx, dest, "test-")
	if err != nil || path != fork.Path {
		t.Fatal(err, path)
	}
	for _, id := range []string{"", "..", "/a", "a/b", "a.", "_a", "a b", "a:"} {
		if _, err = OpenID(ctx, dir, id, true); err == nil {
			t.Errorf("accepted %q", id)
		}
	}
	mem, err := OpenID(ctx, dir, "a", true)
	if err != nil || mem.Path != "" || mem.ID != "a" {
		t.Fatal(mem, err)
	}
}

func TestConcurrentSessionCreation(t *testing.T) {
	dir := t.TempDir()
	paths := make(chan string, 6)
	for range cap(paths) {
		go func() {
			log, err := OpenID(t.Context(), dir, "job", false)
			if err != nil {
				t.Error(err)
				paths <- ""
				return
			}
			paths <- log.Path
		}()
	}
	first := <-paths
	for range cap(paths) - 1 {
		if path := <-paths; path != first {
			t.Errorf("%s != %s", path, first)
		}
	}
}
