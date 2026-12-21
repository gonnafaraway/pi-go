// Package extensions loads explicitly requested Pi modules in a Go-hosted JS VM.
package extensions

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
)

// The bridge only exchanges JSON with Go. No Node globals or host filesystem
// objects are installed in the VM.
//
//go:embed bridge.js
var bridge string

type runtime struct {
	virtuals     []catalog.Model
	modelChanged func() error
	models       ModelRegistry
	waitForIO    func(func(context.Context) (any, error)) (any, error)
	mcpEvents    *mcpEvents
	servers      *agent.MCPRegistry
	file         string
	catalogs     []string
	ui           func(string, object) any
	log          *session.Log
	commands     []resources.Command
	events       []string
	vm           *goja.Runtime
	dispatch     goja.Callable
	cwd          string
}

func load(ctx context.Context, file string) (*runtime, []agent.Tool, error) {
	return loadModule(ctx, file, new(agent.MCPRegistry))
}

func loadModule(ctx context.Context, file string, servers *agent.MCPRegistry) (*runtime, []agent.Tool, error) {
	location, err := moduleLocation(file)
	if err != nil {
		return nil, nil, err
	}
	code := api.Build(api.BuildOptions{
		Define: location,
		EntryPoints: []string{
			file,
		},
		Bundle:   true,
		Write:    false,
		Format:   api.FormatCommonJS,
		Target:   api.ES2020,
		Platform: api.PlatformNode,
		External: []string{"@earendil-works/*", "@mariozechner/*", "@sinclair/typebox", "typebox"},
		LogLevel: api.LogLevelSilent,
	})
	if len(code.OutputFiles) == 0 && len(code.Errors) == 0 {
		return nil, nil, errors.New("empty extension bundle")
	}
	if len(code.Errors) > 0 {
		return nil, nil, errors.New(code.Errors[0].Text)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	rt := &runtime{vm: goja.New(), cwd: cwd, servers: servers, file: file}
	rt.vm.SetMaxCallStackSize(2048)
	if err := rt.vm.Set("__piSession", rt.sessionCall); err != nil {
		return nil, nil, err
	}
	if err := rt.vm.Set("__piUI", rt.uiCall); err != nil {
		return nil, nil, err
	}
	for name, fn := range map[string]any{"__piPathJoin": filepath.Join, "__piDirname": filepath.Dir, "__piFileURLToPath": localFilePath} {
		if err := rt.vm.Set(name, fn); err != nil {
			return nil, nil, err
		}
	}
	stop := rt.interruptAfter(ctx, 5*time.Second)
	v, err := rt.vm.RunString(
		strings.Replace(bridge, "/* PI_EXTENSION_BUNDLE */", string(code.OutputFiles[0].Contents), 1),
	)
	stop()
	if err != nil {
		return nil, nil, err
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return nil, nil, errors.New("invalid extension module")
	}
	rt.dispatch = fn
	var init struct {
		Catalogs []string
		Tools    []agent.Tool
		Commands []resources.Command
		Events   []string
	}
	_, err = rt.call(ctx, object{"type": "init"}, &init)
	rt.commands, rt.events = init.Commands, init.Events
	rt.catalogs = init.Catalogs
	for i := range rt.commands {
		rt.commands[i].Source = "extension"
		rt.commands[i].SourceInfo = resources.Source{Source: "cli", Scope: "temporary", Origin: "top-level", Path: file}
	}
	return rt, init.Tools, err
}

func (r *runtime) interruptAfter(ctx context.Context, budget time.Duration) func() {
	timed, cancel := context.WithTimeout(ctx, budget)
	done := make(chan struct{})
	stop := context.AfterFunc(timed, func() { r.vm.Interrupt(timed.Err()); close(done) })
	return func() {
		if !stop() {
			<-done
		}
		cancel()
		r.vm.ClearInterrupt()
	}
}

func (r *runtime) call(ctx context.Context, event object, dst any) ([]string, error) {
	notes, err := r.invoke(ctx, event, dst)
	return append(notes, r.mcpEvents.drain(ctx)...), err
}

func (r *runtime) invoke(ctx context.Context, event object, dst any) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if event["cwd"] == nil {
		event["cwd"] = r.cwd
	}
	event["hasUI"] = agent.CurrentUI(ctx) != nil
	raw, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	v, err := r.dispatchEvent(ctx, raw)
	if err != nil {
		return nil, err
	}
	promise, ok := v.Export().(*goja.Promise)
	if !ok || promise.State() == goja.PromiseStatePending {
		return nil, errors.New("extension did not settle synchronously")
	}
	if promise.State() == goja.PromiseStateRejected {
		return nil, fmt.Errorf("extension rejected: %s", promise.Result().String())
	}
	var reply struct {
		Models  []catalog.Model
		Result  json.RawMessage
		Updates []agent.ToolUpdate
		Notes   []string
	}
	if err := json.Unmarshal([]byte(promise.Result().String()), &reply); err != nil {
		return nil, err
	}
	if reply.Models != nil {
		r.virtuals = reply.Models
		if r.modelChanged != nil {
			if err := r.modelChanged(); err != nil {
				return nil, err
			}
		}
	}
	// Dispatch after the JS call settles so an observer can enter the same VM.
	for _, update := range reply.Updates {
		agent.ReportToolUpdate(ctx, update)
	}
	if len(reply.Result) > 0 {
		err = json.Unmarshal(reply.Result, dst)
	}
	return reply.Notes, err
}
