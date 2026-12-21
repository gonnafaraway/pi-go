package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/integration/local/filesearch"
	"github.com/gonnafaraway/pi-go/internal/integration/local/filesystem"
	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

type (
	object    = map[string]any
	operation struct {
		Targets            []pienv.WatchTarget
		Cols, Rows         int
		Target             uint32
		MaxDirectories     *int
		PollIntervalMS     int64
		Query              *string
		Limit              *int
		Defer              []string
		StartLine, EndLine *uint64
		pienv.ListOptions
		commandOptions
		Op, Path, To, Mode                 string
		Protocol                           int
		Handle                             int
		Offset                             *int64
		Size                               int64
		Length, Max                        int
		Append, NoFollow, Recursive, Force bool
		Keep                               json.RawMessage
		Scope                              *string
		ID                                 string
		From                               int64
		Parents                            *bool
	}
)

type files struct {
	searches map[int]*filesearch.FileSearch
	handles  map[int]*os.File
	seq      int
}

func (fs *files) keep(f *os.File) int { fs.seq++; fs.handles[fs.seq] = f; return fs.seq }
func info(stat os.FileInfo) object {
	kind := "other"
	switch {
	case stat.IsDir():
		kind = "directory"
	case stat.Mode().IsRegular():
		kind = "file"
	case stat.Mode()&os.ModeSymlink != 0:
		kind = "symlink"
	}
	dev, ino := filesystem.Identity(stat)
	return object{
		"name":      stat.Name(),
		"kind":      kind,
		"size":      stat.Size(),
		"mtimeSec":  stat.ModTime().Unix(),
		"mtimeNsec": stat.ModTime().Nanosecond(),
		"dev":       dev,
		"ino":       ino,
	}
}

func hello() object {
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	exe, _ := os.Executable()
	platform := runtime.GOOS
	if platform == "darwin" {
		platform = "macos"
	}
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch64"
	}
	result := object{
		"protocol":  1,
		"version":   "1.10.0-go",
		"os":        platform,
		"arch":      arch,
		"home":      home,
		"tmpdir":    os.TempDir(),
		"cwd":       cwd,
		"driveCwds": map[string]string{},
		"pid":       os.Getpid(),
		"exe":       exe,
		"features":  []string{"listFiles", "search", "watch", "pty", "process"},
	}
	if platform == "windows" {
		result["dataHome"] = os.Getenv("LOCALAPPDATA")
	}
	return result
}

func (fs *files) run(q operation, data []byte) (object, []byte, error) {
	empty := object{}
	path := q.Path
	if path != "" && !filepath.IsAbs(path) {
		return nil, nil, syscall.EINVAL
	}
	switch q.Op {
	case "hello":
		if q.Protocol != 1 {
			return nil, nil, syscall.EINVAL
		}
		return hello(), nil, nil
	case "searchOpen":
		search, err := filesearch.OpenSearch(
			context.Background(),
			path,
			filesearch.SearchOptions{
				GitIgnore:  q.GitIgnore,
				Exclude:    q.Exclude,
				Defer:      q.Defer,
				MaxEntries: q.MaxEntries,
			},
		)
		if err != nil {
			return nil, nil, err
		}
		if fs.searches == nil {
			fs.searches = map[int]*filesearch.FileSearch{}
		}
		fs.seq++
		fs.searches[fs.seq] = search
		return object{"handle": fs.seq}, nil, nil
	case "lstat":
		st, err := os.Lstat(path)
		if err != nil {
			return nil, nil, err
		}
		return info(st), nil, nil
	case "realpath":
		p, err := filepath.EvalSymlinks(path)
		return object{"path": p}, nil, err
	case "mkdir":
		if q.Recursive {
			return empty, nil, filesystem.MkdirParents(path)
		}
		return empty, nil, os.Mkdir(path, 0o777)
	case "mkdtemp":
		p, err := filesystem.TempDirectory(path)
		return object{"path": p}, nil, err
	case "rename":
		if !filepath.IsAbs(q.To) {
			return nil, nil, syscall.EINVAL
		}
		return empty, nil, os.Rename(path, q.To)
	case "truncate":
		return empty, nil, os.Truncate(path, q.Size)
	case "rm":
		return empty, nil, filesystem.RemovePath(path, q.Recursive, q.Force)
	case "fsyncdir":
		return empty, nil, filesystem.SyncDirectory(path)
	case "fsync":
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			return nil, nil, &pienv.Error{Code: "EISDIR", Path: path, Message: "cannot sync a directory as a file"}
		}
		file, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return nil, nil, err
		}
		return empty, nil, errors.Join(file.Sync(), file.Close())
	case "write":
		var keep bool
		if len(q.Keep) != 0 && json.Unmarshal(q.Keep, &keep) != nil {
			return nil, nil, syscall.EINVAL
		}
		if q.Parents == nil || *q.Parents {
			if err := filesystem.MkdirParents(filepath.Dir(path)); err != nil {
				return nil, nil, err
			}
		}
		flags := os.O_CREATE | os.O_WRONLY
		if q.Append {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		f, err := os.OpenFile(path, flags, 0o666)
		if err != nil {
			return nil, nil, err
		}
		_, err = f.Write(data)
		if err == nil && keep {
			return object{"handle": fs.keep(f)}, nil, nil
		}
		return empty, nil, errors.Join(err, f.Close())
	case "open", "opendir":
		st, err := os.Lstat(path)
		if err != nil {
			return nil, nil, err
		}
		if q.NoFollow && st.Mode()&os.ModeSymlink != 0 {
			return nil, nil, &pienv.Error{Code: "SYMLINK", Path: path, Message: "final path is a symbolic link"}
		}
		if st.Mode()&os.ModeSymlink != 0 {
			st, err = os.Stat(path)
			if err != nil {
				return nil, nil, err
			}
		}
		if q.Op == "opendir" && !st.IsDir() {
			return nil, nil, &pienv.Error{Code: "ENOTDIR", Path: path, Message: "not a directory"}
		}
		if q.Op == "open" && q.Mode != "read" && !st.Mode().IsRegular() {
			if st.IsDir() {
				return nil, nil, syscall.EISDIR
			}
			return nil, nil, &pienv.Error{Code: "NOT_REGULAR", Path: path, Message: "not a regular file"}
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, nil, err
		}
		actual, err := f.Stat()
		if err != nil || !os.SameFile(st, actual) {
			_ = f.Close()
			return nil, nil, syscall.EINVAL
		}
		reply := object{"handle": fs.keep(f)}
		if q.Op == "open" {
			if q.Mode == "read" {
				reply["stat"] = info(actual)
			} else {
				reply["info"] = info(actual)
			}
		}
		return reply, nil, nil
	case "close", "writeChunk", "pread", "fstat", "readdir":
		return fs.handle(q, data)
	default:
		return nil, nil, syscall.ENOTSUP
	}
}

func (fs *files) handle(q operation, data []byte) (object, []byte, error) {
	if q.Op == "close" && fs.searches[q.Handle] != nil {
		fs.searches[q.Handle].Close()
		delete(fs.searches, q.Handle)
		return object{}, nil, nil
	}
	f := fs.handles[q.Handle]
	if f == nil {
		if q.Op == "close" {
			return object{}, nil, nil
		}
		return nil, nil, syscall.EBADF
	}
	switch q.Op {
	case "close":
		delete(fs.handles, q.Handle)
		return object{}, nil, f.Close()
	case "writeChunk":
		_, err := f.Write(data)
		if err != nil {
			delete(fs.handles, q.Handle)
			_ = f.Close()
		}
		return object{}, nil, err
	case "pread":
		if q.Length < 0 || q.Offset != nil && *q.Offset < 0 {
			return nil, nil, syscall.EINVAL
		}
		buf := make([]byte, min(q.Length, pienv.MaxFrame-11))
		var n int
		var err error
		if q.Offset == nil {
			n, err = f.Read(buf)
		} else {
			n, err = f.ReadAt(buf, *q.Offset)
		}
		if errors.Is(err, io.EOF) {
			err = nil
		}
		return object{}, buf[:n], err
	case "readdir":
		if q.Max < 1 {
			return nil, nil, syscall.EINVAL
		}
		limit := min(q.Max, 4096)
		entries, err := f.Readdir(limit)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, nil, err
		}
		rows := make([]object, 0, len(entries))
		for _, st := range entries {
			rows = append(rows, object{"name": st.Name(), "info": info(st)})
		}
		return object{"entries": rows, "done": len(entries) < limit}, nil, nil
	default:
		st, err := f.Stat()
		if err != nil {
			return nil, nil, err
		}
		return info(st), nil, nil
	}
}

func resultFrame(id uint32, result any, err error) pienv.Frame {
	kind := pienv.Result
	if err != nil {
		kind = pienv.Failure
		result = failure(err)
	}
	raw, _ := json.Marshal(result)
	return pienv.Frame{Type: kind, ID: id, JSON: raw}
}

func failure(err error) *pienv.Error {
	var remote *pienv.Error
	if errors.As(err, &remote) {
		return remote
	}
	e := &pienv.Error{Code: "unknown", Message: err.Error()}
	var pe *os.PathError
	if errors.As(err, &pe) {
		e.Syscall = pe.Op
		e.Path = pe.Path
	}
	for _, item := range []struct {
		err  error
		code string
	}{{os.ErrNotExist, "ENOENT"}, {os.ErrExist, "EEXIST"}, {os.ErrPermission, "EACCES"}, {syscall.EINVAL, "EINVAL"}, {syscall.EBADF, "EBADF"}, {syscall.ENOTDIR, "ENOTDIR"}, {syscall.EISDIR, "EISDIR"}, {syscall.ELOOP, "ELOOP"}, {syscall.ENOTSUP, "ENOTSUP"}, {syscall.ENAMETOOLONG, "ENAMETOOLONG"}} {
		if errors.Is(err, item.err) {
			e.Code = item.code
			break
		}
	}
	return e
}

// Serve runs a trusted stdio file and command service. A token synchronizes the stream and
// does not authenticate peers. The caller must provide an authenticated pipe.
func Serve(ctx context.Context, in io.ReadCloser, out io.Writer, token string) error {
	return serve(ctx, in, out, token, "")
}

// ServeDaemon enables kept terminals when this executable also implements the hold command.
func ServeDaemon(ctx context.Context, in io.ReadCloser, out io.Writer, token string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		exe = ""
	}
	return serve(ctx, in, out, token, exe)
}

func serve(ctx context.Context, in io.ReadCloser, out io.Writer, token, exe string) error {
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return errors.New("invalid sync token")
	}
	if _, err := fmt.Fprintf(out, "PI-ENV %s\n", token); err != nil {
		return err
	}
	fs := files{handles: map[int]*os.File{}}
	defer func() {
		for _, search := range fs.searches {
			search.Close()
		}
		for _, f := range fs.handles {
			_ = f.Close()
		}
	}()
	var mu sync.Mutex
	send := func(frame pienv.Frame) error { mu.Lock(); defer mu.Unlock(); return pienv.WriteFrame(out, frame) }
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stop()
	timer := time.AfterFunc(30*time.Second, cancel)
	defer timer.Stop()
	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if send(pienv.Frame{Type: pienv.Ping}) != nil {
					cancel()
					return
				}
			}
		}
	}()
	var jobs sync.WaitGroup
	var running sync.Map
	processes := &processSet{inputs: make(map[uint32]*processInput)}
	terminals := &terminalSet{
		active:     make(map[uint32]*activeTerminal),
		links:      make(map[uint32]*holderLink),
		executable: exe,
	}
	defer func() { cancel(); jobs.Wait() }()
	ready := false
	for {
		f, err := pienv.ReadFrame(in)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		timer.Reset(30 * time.Second)
		if f.Type == pienv.Cancel {
			if stop, ok := running.Load(f.ID); ok {
				var req struct{ Mode string }
				_ = json.Unmarshal(f.JSON, &req)
				var cause error
				if req.Mode == "kill" {
					cause = errKill
				}
				stop.(context.CancelCauseFunc)(cause)
			}
			continue
		}
		if f.Type == pienv.Ping {
			continue
		}
		if f.Type != pienv.Request {
			return errors.New("unexpected pi-env frame type")
		}
		var q operation
		var result object
		reply := pienv.Frame{Type: pienv.Result, ID: f.ID}
		if !utf8.Valid(f.JSON) || json.Unmarshal(f.JSON, &q) != nil || !ready && q.Op != "hello" {
			err = syscall.EINVAL
		} else {
			switch q.Op {
			case "listFiles",
				"exec",
				"process",
				"scanLines",
				"searchQuery",
				"watch",
				"pty",
				"ptyAttach",
				"ptyList",
				"ptyClose":
				search := fs.searches[q.Handle]
				file := fs.handles[q.Handle]
				task, abort := context.WithCancelCause(ctx)
				if _, loaded := running.LoadOrStore(f.ID, abort); loaded {
					abort(nil)
					return errors.New("duplicate request ID")
				}
				jobs.Go(func() {
					defer abort(nil)
					defer running.Delete(f.ID)
					var response pienv.Frame
					switch q.Op {
					case "pty", "ptyAttach", "ptyList", "ptyClose":
						if q.Op == "pty" && len(q.Keep) == 0 {
							response = terminals.run(task, f.ID, q, send)
						} else {
							response = terminals.kept(task, f, q, send)
						}
					case "process":
						response = processes.run(task, f.ID, q, send)
					case "watch":
						response = watchFrame(task, f.ID, q, send)
					case "exec":
						response = execFrame(task, f.ID, q, send)
					case "searchQuery":
						response = searchFrame(task, f.ID, search, q)
					case "scanLines":
						response = scanFrame(task, f.ID, file, q)
					default:
						response = listingFrame(task, f.ID, q)
					}
					if send(response) != nil {
						cancel()
					}
				})
				continue
			case "processWrite", "processCloseStdin":
				result, err = processes.control(q, f.Data)
			case "ptyWrite", "ptyResize", "ptyForeground":
				result, err = terminals.control(q, f.Data)
			default:
				result, reply.Data, err = fs.run(q, f.Data)
			}
			if q.Op == "hello" && err == nil {
				ready = true
				if exe != "" {
					result["features"] = append(result["features"].([]string), "keptPty")
				}
			}
		}
		if err != nil {
			reply.Type = pienv.Failure
			reply.Data = nil
			reply.JSON, _ = json.Marshal(failure(err))
		} else {
			reply.JSON, _ = json.Marshal(result)
		}
		if err = send(reply); err != nil {
			return err
		}
	}
}
