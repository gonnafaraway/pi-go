package pienv

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"syscall"
)

type ListOptions struct {
	Hidden, GitIgnore               *bool
	Exclude                         []string
	MaxEntries, MaxBytes, TimeoutMS *int
}
type (
	Entry   struct{ Path, Kind string }
	Listing struct {
		Entries   []Entry
		Truncated bool
	}
)

func (c *Connection) ListFiles(ctx context.Context, path string, o ListOptions) (Listing, error) {
	if !slices.Contains(c.Hello.Features, "listFiles") {
		return Listing{}, &Error{Code: "ENOTSUP", Message: "listFiles unavailable"}
	}
	fields := object{"path": path}
	if o.Hidden != nil {
		fields["hidden"] = *o.Hidden
	}
	if o.GitIgnore != nil {
		fields["gitignore"] = *o.GitIgnore
	}
	if o.Exclude != nil {
		fields["exclude"] = o.Exclude
	}
	for key, n := range map[string]*int{"maxEntries": o.MaxEntries, "maxBytes": o.MaxBytes, "timeoutMs": o.TimeoutMS} {
		if n != nil {
			if *n < 0 {
				return Listing{}, syscall.EINVAL
			}
			fields[key] = *n
		}
	}
	var result struct {
		Count     int
		Truncated bool
	}
	data, err := c.Call(ctx, "listFiles", fields, nil, &result, nil)
	if err != nil {
		return Listing{}, err
	}
	listing := Listing{Truncated: result.Truncated}
	for len(data) > 0 {
		record, rest, found := bytes.Cut(data, []byte{0})
		if !found || len(record) < 2 {
			return Listing{}, errors.New("invalid listFiles record")
		}
		kind := map[byte]string{'f': "file", 'd': "directory", 'l': "symlink"}[record[0]]
		if kind == "" {
			return Listing{}, errors.New("invalid listFiles kind")
		}
		listing.Entries = append(listing.Entries, Entry{string(record[1:]), kind})
		data = rest
	}
	if len(listing.Entries) != result.Count {
		return Listing{}, errors.New("invalid listFiles count")
	}
	return listing, nil
}
