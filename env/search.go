package env

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

type SearchMatch struct {
	Path  string `json:"path"`
	Dir   bool   `json:"dir"`
	Marks []int  `json:"marks,omitempty"`
}
type SearchResults struct {
	Matches   []SearchMatch `json:"matches"`
	Scanned   int           `json:"scanned"`
	Complete  bool          `json:"complete"`
	Truncated bool          `json:"truncated"`
}

type indexedPath struct {
	path string
	dir  bool
	cost int
}

// FileSearch owns a background directory walk. Entries are immutable once published.
type FileSearch struct {
	ctx         context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	root        string
	options     SearchOptions
	ignored     map[string]bool
	entries     []indexedPath
	directories map[string]string
	deferred    map[string]indexedPath
	busy        int
	truncated   bool
}
type SearchOptions struct {
	GitIgnore      *bool
	Exclude, Defer []string
	MaxEntries     *int
}

func OpenSearch(ctx context.Context, root string, opts SearchOptions) (*FileSearch, error) {
	if !filepath.IsAbs(root) || opts.MaxEntries != nil && *opts.MaxEntries < 0 {
		return nil, syscall.EINVAL
	}
	st, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, &Error{Code: "ENOTDIR", Message: "search root must be a directory", Path: root}
	}
	opts.Exclude = slices.Clone(opts.Exclude)
	opts.Defer = slices.Clone(opts.Defer)
	if opts.MaxEntries != nil {
		n := *opts.MaxEntries
		opts.MaxEntries = &n
	}
	if opts.GitIgnore != nil {
		v := *opts.GitIgnore
		opts.GitIgnore = &v
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &FileSearch{
		ctx:         ctx,
		cancel:      cancel,
		root:        root,
		options:     opts,
		directories: map[string]string{},
		deferred:    map[string]indexedPath{},
		busy:        1,
	}
	go func() {
		if opts.GitIgnore == nil || *opts.GitIgnore {
			s.ignored = tools.IgnoredPaths(ctx, root)
		}
		s.walk(indexedPath{})
	}()
	return s, nil
}
func (s *FileSearch) Close() { s.cancel() }
func (s *FileSearch) delay(name string) bool {
	for _, pattern := range s.options.Defer {
		if name == pattern || strings.HasPrefix(pattern, "*.") && strings.HasSuffix(name, pattern[1:]) {
			return true
		}
	}
	return false
}

func (s *FileSearch) walk(start indexedPath) {
	defer func() { s.mu.Lock(); s.busy--; s.mu.Unlock() }()
	limit := 500000
	if s.options.MaxEntries != nil {
		limit = *s.options.MaxEntries
	}
	levels := map[int][]string{start.cost: {start.path}}
	for cost := start.cost; len(levels) > 0; cost++ {
		dirs := levels[cost]
		delete(levels, cost)
		for _, dir := range dirs {
			if s.ctx.Err() != nil {
				return
			}
			absolute := filepath.Join(s.root, filepath.FromSlash(dir))
			st, err := os.Lstat(absolute)
			if err != nil || !st.IsDir() {
				continue
			}
			children, err := os.ReadDir(absolute)
			if err != nil {
				continue
			}
			for _, child := range children {
				if s.ctx.Err() != nil {
					return
				}
				name := child.Name()
				if name == ".git" || slices.Contains(s.options.Exclude, name) ||
					s.ignored[filepath.Join(absolute, name)] {
					continue
				}
				rel := name
				if dir != "" {
					rel = dir + "/" + name
				}
				next := cost + 1
				if strings.HasPrefix(name, ".") {
					next += 3
				}
				entry := indexedPath{path: rel, dir: child.IsDir(), cost: next}
				s.mu.Lock()
				if len(s.entries) >= limit {
					s.truncated = true
					s.mu.Unlock()
					return
				}
				s.entries = append(s.entries, entry)
				if entry.dir {
					s.directories[rel] = rel
					key := strings.ToLower(rel)
					if _, ok := s.directories[key]; !ok {
						s.directories[key] = rel
					}
					if s.delay(name) {
						s.deferred[rel] = entry
					} else {
						levels[next] = append(levels[next], rel)
					}
				}
				s.mu.Unlock()
			}
		}
	}
}

func (s *FileSearch) scope(query string) (string, string) {
	var scope string
	for {
		name, rest, found := strings.Cut(query, "/")
		if !found {
			break
		}
		dir, ok := s.directories[scope+name]
		if !ok {
			dir, ok = s.directories[strings.ToLower(scope+name)]
		}
		if !ok {
			break
		}
		if entry, ok := s.deferred[dir]; ok && !s.truncated {
			delete(s.deferred, dir)
			s.busy++
			go s.walk(entry)
		}
		scope, query = dir+"/", rest
	}
	return scope, query
}

func (s *FileSearch) Query(ctx context.Context, text string, limit int) (SearchResults, error) {
	if err := s.ctx.Err(); err != nil {
		return SearchResults{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchResults{}, err
	}
	s.mu.Lock()
	scope, rest := s.scope(strings.TrimPrefix(text, "./"))
	items := s.entries
	result := SearchResults{
		Scanned:   len(items),
		Complete:  s.busy == 0,
		Truncated: s.truncated,
		Matches:   []SearchMatch{},
	}
	s.mu.Unlock()
	matches, err := rankPaths(ctx, s.ctx, items, scope, rest, max(1, min(200, limit)))
	if err != nil {
		return SearchResults{}, err
	}
	result.Matches = matches
	return result, nil
}

func searchFrame(ctx context.Context, id uint32, s *FileSearch, q operation) Frame {
	var err error
	var result SearchResults
	limit := 20
	if q.Limit != nil {
		limit = *q.Limit
	}
	switch {
	case s == nil:
		err = syscall.EBADF
	case q.Query == nil || limit < 0:
		err = syscall.EINVAL
	default:
		result, err = s.Query(ctx, *q.Query, limit)
	}
	if err != nil {
		raw, _ := json.Marshal(failure(err))
		return Frame{Type: Failure, ID: id, JSON: raw}
	}
	raw, _ := json.Marshal(result)
	return Frame{Type: Result, ID: id, JSON: raw}
}
