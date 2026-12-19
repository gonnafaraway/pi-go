package env

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileProtocol(t *testing.T) {
	fs := files{handles: map[int]*os.File{}}
	root := t.TempDir()
	prefix := filepath.Join(root, "test-")
	temp, _, err := fs.run(operation{Op: "mkdtemp", Path: prefix}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := temp["path"].(string)
	if !strings.HasPrefix(dir, prefix) || len(dir) != len(prefix)+6 {
		t.Fatal(dir)
	}
	file := filepath.Join(dir, "sample")
	if _, _, err = fs.run(operation{Op: "write", Path: file}, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	st, _, err := fs.run(operation{Op: "lstat", Path: file}, nil)
	if err != nil || st["ino"] == uint64(0) {
		t.Fatal(st, err)
	}
	opened, _, err := fs.run(operation{Op: "open", Path: file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	handle := opened["handle"].(int)
	actual, _, err := fs.run(operation{Op: "fstat", Handle: handle}, nil)
	if err != nil || actual["ino"] != st["ino"] || actual["dev"] != st["dev"] {
		t.Fatal(actual, st, err)
	}
	for range 2 {
		if _, _, err = fs.run(operation{Op: "close", Handle: handle}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ op, path, code string }{
		{"fsyncdir", file, "ENOTDIR"}, {"fsync", dir, "EISDIR"}, {"mkdir", file, "EEXIST"}, {"rm", dir, "ERR_FS_EISDIR"}, {"rm", filepath.Join(dir, "missing"), "ENOENT"},
	} {
		_, _, err = fs.run(operation{Op: tc.op, Path: tc.path, Recursive: tc.op == "mkdir"}, nil)
		if err == nil || failure(err).Code != tc.code {
			t.Fatal(tc, err)
		}
	}
	if _, _, err = fs.run(operation{Op: "fsyncdir", Path: dir}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err = fs.run(operation{Op: "rm", Path: dir, Recursive: true}, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err = fs.run(operation{Op: "rm", Path: dir, Force: true}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestRemoveDoesNotFollowLink(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	if err := removePath(link, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}
