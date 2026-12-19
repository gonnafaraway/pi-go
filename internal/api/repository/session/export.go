package session

import (
	"encoding/json"
	"errors"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

const htmlPage = `<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>{{.Title}} · Pi</title>
<style>
:root{color-scheme:light dark;font:16px/1.6 system-ui,sans-serif}
body{max-width:850px;margin:5vh auto;padding:0 5vw 10vh}
h1{letter-spacing:-.04em}header{border-bottom:2px solid #718094;padding-bottom:24px}
article{border-bottom:1px solid #8593a655;padding:20px 0}
h2,summary{font-size:.85rem;letter-spacing:.08em;text-transform:uppercase}
.user h2{color:#168d85}.assistant h2{color:#678ade}
pre{white-space:pre-wrap;overflow-wrap:anywhere;font:inherit}
code,details pre{font:14px/1.5 monospace}details{background:#8999a914;padding:1em;border-radius:8px}
summary{cursor:pointer}code{overflow-wrap:anywhere}
</style><body><header><h1>{{.Title}}</h1><code>{{.ID}}</code></header>
{{range .Entries}}{{if .Message}}<article class="{{.Message.Role}}">
{{if eq .Message.Role "toolResult"}}<details><summary>{{.Message.ToolName}} · {{if .Message.IsError}}Error{{else}}Result{{end}}</summary><pre>{{text .Message}}</pre></details>
{{else}}<h2>{{.Message.Role}}</h2>{{range .Message.Content}}{{if eq .Type "toolCall"}}<details><summary>{{.Name}}</summary><pre>{{args .Arguments}}</pre></details>{{else}}<pre>{{.Text}}</pre>{{end}}{{end}}{{end}}
</article>{{else if .Summary}}<article><h2>Summary</h2><pre>{{.Summary}}</pre></article>{{end}}{{end}}</body></html>`

func (l *Log) Export(path string) (string, error) {
	if path == "" {
		path = strings.TrimSuffix(l.Path, filepath.Ext(l.Path)) + ".html"
		if l.Path == "" {
			path = l.ID + ".html"
		}
	}
	if !strings.EqualFold(filepath.Ext(path), ".html") {
		return "", errors.New("output must end in .html")
	}
	title := l.Name
	if title == "" {
		title = "Pi session"
	}
	t, err := template.New("session").
		Funcs(template.FuncMap{"text": Text, "args": func(b json.RawMessage) string { return string(b) }}).
		Parse(htmlPage)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	data := struct {
		Title, ID string
		Entries   []Entry
	}{title, l.ID, l.branch(l.parent)}
	err = errors.Join(t.Execute(f, data), f.Close())
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return filepath.Abs(path)
}
