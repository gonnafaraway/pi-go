package execution

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filesearch"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

func TestSearchProtocol(t *testing.T) {
	server, client := net.Pipe()
	ctx := t.Context()
	go func() { _ = Serve(ctx, server, server, "test"); _ = server.Close() }()
	c, err := pienv.Connect(ctx, client, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	root := t.TempDir()
	if err = os.WriteFile(filepath.Join(root, "test.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var opened struct{ Handle int }
	if _, err = c.Call(ctx, "searchOpen", object{"path": root, "gitignore": false}, nil, &opened, nil); err != nil {
		t.Fatal(err)
	}
	params := object{"handle": opened.Handle, "query": "txt"}
	deadline := time.Now().Add(5 * time.Second)
	var result filesearch.SearchResults
	for !result.Complete {
		if _, err = c.Call(ctx, "searchQuery", params, nil, &result, nil); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("walk incomplete")
		}
	}
	if len(result.Matches) != 1 || result.Matches[0].Path != "test.txt" {
		t.Fatal(result)
	}
	if _, err = c.Call(ctx, "close", object{"handle": opened.Handle}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	_, err = c.Call(ctx, "searchQuery", params, nil, &result, nil)
	var remote *pienv.Error
	if !errors.As(err, &remote) || remote.Code != "EBADF" {
		t.Fatal(err)
	}
}
