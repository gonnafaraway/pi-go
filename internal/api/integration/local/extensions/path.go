package extensions

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
)

// These helpers only transform path strings. They cannot open files or
// obtain a handle to the host filesystem.
func moduleLocation(file string) (map[string]string, error) {
	path, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	defs := make(map[string]string)
	for key, value := range map[string]string{"import.meta.url": u.String(), "import.meta.dirname": filepath.Dir(path), "import.meta.filename": path} {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		defs[key] = string(raw)
	}
	return defs, nil
}

func localFilePath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.User != nil || u.Host != "" && u.Host != "localhost" ||
		!strings.HasPrefix(u.Path, "/") {
		return ""
	}
	path := u.Path
	if filepath.Separator == '\\' {
		path = strings.TrimPrefix(path, "/")
	}
	if !filepath.IsAbs(filepath.FromSlash(path)) {
		return ""
	}
	return filepath.FromSlash(path)
}
