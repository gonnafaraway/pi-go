package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/service/coding"
)

func listModels(ctx context.Context, o config.Options, out, stderr io.Writer, startup *coding.Startup) error {
	registry, err := startup.ModelRegistry(ctx, o, stderr)
	if err != nil {
		return err
	}
	rows, err := registry.SearchChats(o.Query)
	if err != nil {
		return err
	}
	for _, m := range rows {
		status := "catalog-only"
		if registry.Has(m.Provider) {
			status = "configured-adapter"
		}
		if _, err = fmt.Fprintf(
			out,
			"%s\t%s\t%s\t%d\t%s\n",
			m.Provider,
			m.ID,
			m.API,
			m.ContextWindow,
			status,
		); err != nil {
			return err
		}
	}

	// Show the local preset only when the profile has no real Ollama inventory.
	for range registry.ChatModels("ollama") {
		return nil
	}
	preset := config.Providers()["ollama"]
	label := "ollama/" + strings.ToLower(preset.Model)
	for _, word := range strings.Fields(strings.ToLower(o.Query)) {
		if !strings.Contains(label, word) {
			return nil
		}
	}
	_, err = fmt.Fprintf(out, "ollama\t%s\t%s\t0\tlocal\n", preset.Model, config.DefaultAPI("ollama"))
	return err
}
