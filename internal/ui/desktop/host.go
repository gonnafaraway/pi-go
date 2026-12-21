package desktop

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	desktopapi "github.com/gonnafaraway/pi-go/internal/handlers/roam"
	"github.com/gonnafaraway/pi-go/internal/integration/local/roam"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

//go:embed web
var assets embed.FS

type localPi interface {
	Origin(context.Context) (string, error)
	OwnerLink(context.Context) (string, error)
}

// A missing local endpoint is the only reason to start an embedded server.
// A failed identity check or a busy server must never change the selected Pi.
func openHost(
	ctx context.Context,
	client roam.Client,
	profile string,
	factory coding.Factory,
) (localPi, func() error, error) {
	_, err := client.Status(ctx)
	if err == nil {
		return client, func() error { return nil }, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return nil, nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	dir := filepath.Join(root, "pi-go", "desktop", profile, fmt.Sprintf("%x", sha256.Sum256([]byte(cwd))))
	return embeddedHost(ctx, dir, cwd, client.Protocol == roam.LegacyP4, factory)
}

func embeddedHost(
	ctx context.Context,
	dir, cwd string,
	legacy bool,
	factory coding.Factory,
) (localPi, func() error, error) {
	web, err := fs.Sub(assets, "web")
	if err != nil {
		return nil, nil, err
	}
	workspace, err := factory.OpenWorkspace(dir)
	if err != nil {
		return nil, nil, err
	}
	server, err := desktopapi.Start(ctx, workspace, cwd, http.FileServerFS(web), legacy)
	if err != nil {
		return nil, nil, errors.Join(err, workspace.Close())
	}
	return server, func() error { return errors.Join(server.Close(), workspace.Close()) }, nil
}
