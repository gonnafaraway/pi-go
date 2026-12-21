package execution

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestListingBounds(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"a", ".git", "exclude"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a/x", ".git/config", "exclude/b", ".hidden", "z"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	server, client := net.Pipe()
	go func() { _ = Serve(ctx, server, server, "test"); _ = server.Close() }()
	c, err := pienv.Connect(ctx, client, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	opts := pienv.ListOptions{Hidden: new(false), GitIgnore: new(false), Exclude: []string{"exclude"}}
	got, err := c.ListFiles(ctx, dir, opts)
	want := []pienv.Entry{{Path: "a", Kind: "directory"}, {Path: "a/x", Kind: "file"}, {Path: "z", Kind: "file"}}
	if err != nil || got.Truncated || !reflect.DeepEqual(got.Entries, want) {
		t.Fatal(got, err)
	}
	opts.MaxBytes = new(8)
	got, err = c.ListFiles(ctx, dir, opts)
	if err != nil || !got.Truncated || !reflect.DeepEqual(got.Entries, want[:2]) {
		t.Fatal(got, err)
	}
	opts.MaxEntries = new(0)
	got, err = c.ListFiles(ctx, dir, opts)
	if err != nil || !got.Truncated || len(got.Entries) != 0 {
		t.Fatal(got, err)
	}
}
