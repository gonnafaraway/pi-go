package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/integration/local/console"
	"github.com/gonnafaraway/pi-go/internal/integration/local/packages"
)

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func mcpCommand(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" {
		_, err := fmt.Fprintln(
			out,
			"pi mcp add NAME [-l] (--url URL | -- COMMAND [ARG...])\npi mcp remove NAME [-l]\npi mcp list [--json]\npi mcp login NAME [-l] [--timeout SECONDS] [--no-browser]\npi mcp logout NAME [-l]",
		)
		return err
	}
	op := args[0]
	if !slices.Contains([]string{"add", "remove", "list", "login", "logout"}, op) {
		return fmt.Errorf("unknown MCP command %q", op)
	}
	timeout := 5 * time.Minute
	var local, machine, noBrowser bool
	var name, dir string
	var command []string
	entry := map[string]any{}
	headers, vars := map[string]string{}, map[string]string{}
	oauth := map[string]any{}
	for i := 1; i < len(args); i++ {
		k := args[i]
		if k == "--" {
			command = args[i+1:]
			if len(command) == 0 {
				return errors.New("missing server command")
			}
			break
		}
		if k == "-l" || k == "--local" {
			local = true
			continue
		}
		if k == "--no-browser" && op == "login" {
			noBrowser = true
			continue
		}
		if k == "--json" && op == "list" {
			machine = true
			continue
		}
		if !strings.HasPrefix(k, "-") && name == "" {
			name = k
			continue
		}
		if k == "--timeout" && op == "login" && i+1 < len(args) {
			i++
			d, err := time.ParseDuration(args[i] + "s")
			if err != nil || d <= 0 {
				return errors.New("--timeout must be a positive number of seconds")
			}
			timeout = d
			continue
		}
		if i+1 >= len(args) || op != "add" && k != "--agent-dir" {
			return fmt.Errorf("unexpected MCP argument %q", k)
		}
		i++
		v := args[i]
		switch k {
		case "--agent-dir":
			dir = v
		case "--url":
			u, err := url.Parse(v)
			if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
				return errors.New("invalid MCP URL")
			}
			entry["url"] = v
		case "--description", "--cwd", "--exposure":
			entry[k[2:]] = v
		case "--header", "--env":
			key, value, ok := strings.Cut(v, "=")
			if !ok || key == "" || strings.ContainsAny(key, " \t\r\n:") {
				return fmt.Errorf("expected KEY=VALUE for %s", k)
			}
			if k == "--env" {
				vars[key] = value
			} else {
				if strings.ContainsAny(value, "\r\n") {
					return errors.New("invalid header value")
				}
				headers[http.CanonicalHeaderKey(key)] = value
			}
		case "--bearer-token-env-var":
			if !variableName.MatchString(v) {
				return errors.New("invalid token variable")
			}
			headers["Authorization"] = "Bearer ${" + v + "}"
		case "--oauth-scope":
			oauth["scope"] = v
		case "--oauth-callback-url":
			oauth["callbackUrl"] = v
		case "--oauth-auth-server-metadata-url":
			oauth["authServerMetadataUrl"] = v
		case "--oauth-client-registration":
			if !slices.Contains([]string{"auto", "cimd", "dcr"}, v) {
				return errors.New("invalid registration mode")
			}
			oauth["clientRegistration"] = v
		case "--oauth-callback-port":
			port, err := strconv.Atoi(v)
			if err != nil || port < 1 || port > 65535 {
				return errors.New("invalid callback port")
			}
			oauth["callbackPort"] = port
		case "--oauth-client-id", "--oauth-client-name", "--oauth-client-secret":
			oauth[map[string]string{"--oauth-client-id": "clientId", "--oauth-client-name": "clientName", "--oauth-client-secret": "clientSecret"}[k]] = v
		default:
			return fmt.Errorf("unknown MCP option %q", k)
		}
	}
	dir, err := packages.AgentDir(dir)
	if err != nil {
		return err
	}
	if op == "list" {
		if local || name != "" || len(command) > 0 {
			return errors.New("expected mcp list [--json]")
		}
		return listMCP(ctx, dir, out, machine)
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("missing server name")
	}
	if op == "login" || op == "logout" {
		if len(command) > 0 {
			return errors.New("unexpected command")
		}
		files, err := mcpFiles(dir)
		if err != nil {
			return err
		}
		if op == "logout" {
			if err := files.Logout(ctx, name, local); err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "Signed out of MCP server %q.\n", name)
			return err
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		count, err := files.Login(ctx, name, local, console.MCPLoginPrompt(name, in, out, noBrowser))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Connected to MCP server %q (%d tools).\n", name, count)
		return err
	}
	if local {
		dir = ".pi"
	}
	path := filepath.Join(dir, "mcp.json")
	if op == "remove" {
		if len(command) > 0 {
			return errors.New("unexpected command")
		}
		entry = nil
	} else if len(command) > 0 {
		if entry["url"] != nil || len(headers)+len(oauth) > 0 || command[0] == "" {
			return errors.New("invalid stdio server options")
		}
		entry["command"] = command[0]
		entry["args"] = command[1:]
		if len(vars) > 0 {
			entry["env"] = vars
		}
	} else {
		if entry["url"] == nil || len(vars) > 0 || entry["cwd"] != nil {
			return errors.New("expected --url URL or -- COMMAND")
		}
		if len(headers) > 0 {
			entry["headers"] = headers
		}
		if len(oauth) > 0 {
			if oauth["clientRegistration"] == "cimd" && (oauth["clientId"] != nil || oauth["clientName"] != nil) {
				return errors.New("incompatible CIMD options")
			}
			entry["oauth"] = oauth
		}
	}
	if err = mcp.Edit(path, name, entry); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Updated %s (%s)\n", path, name)
	return err
}

func mcpFiles(dir string) (mcp.Files, error) {
	trusted, err := config.ProjectTrusted(dir)
	if err != nil {
		return mcp.Files{}, err
	}
	var files []string
	for _, root := range []string{dir, ".pi"} {
		if root == ".pi" && !trusted {
			continue
		}
		path := filepath.Join(root, "mcp.json")
		if _, err := os.Stat(path); err == nil {
			files = append(files, path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return mcp.Files{}, err
		}
	}
	return mcp.Files{Paths: strings.Join(files, string(os.PathListSeparator)), AgentDir: dir}, nil
}

func listMCP(ctx context.Context, dir string, out io.Writer, machine bool) error {
	files, err := mcpFiles(dir)
	if err != nil {
		return err
	}
	rows, err := files.Inspect(ctx)
	problems := []string{}
	if err != nil {
		problems = append(problems, err.Error())
		rows = []mcp.Status{}
	}
	failed := err != nil
	for _, row := range rows {
		if row.Enabled && row.State != "connected" {
			failed = true
		}
		if machine {
			continue
		}
		_, _ = fmt.Fprintf(out, "%s: %s (%s, %s)\n", row.Name, row.State, row.Exposure, row.Scope)
		if row.Error != "" {
			_, _ = fmt.Fprintln(out, " ", row.Error)
		}
		for _, tool := range row.Tools {
			label := tool
			if mode := row.ToolExposure[tool]; mode != "" {
				label += " (" + mode + ")"
			}
			_, _ = fmt.Fprintln(out, " ", label)
		}
	}
	if machine {
		if err := json.NewEncoder(out).Encode(map[string]any{"servers": rows, "errors": problems}); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "No MCP servers configured.")
	}
	if failed {
		return errors.New("MCP server check failed")
	}
	return nil
}
