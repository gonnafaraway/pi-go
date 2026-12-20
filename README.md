![pi-go • Native coding agent and Go SDK](docs/assets/hero.svg)

<p align="center">
  <a href="https://github.com/gonnafaraway/pi-go/releases/latest"><strong>Download</strong></a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#what-changed-in-go">Benchmarks</a> ·
  <a href="docs/guide.md">Guide</a> ·
  <a href="#go-api">Go SDK</a> ·
  <a href="docs/parity-ru.md">Статус на русском</a>
</p>

**pi-go** lets a model read your code, make edits and run tests from a terminal. You can also embed the same agent loop in a Go application or drive it through JSON and RPC. The CLI runs as a native executable without Node.js.

- **Control image sharing.** Block image attachments and tool results from reaching the chat model while keeping pictures in your local session. See [image settings](docs/guide.md).
- **Choose the tools.** Start with a read-only review, then enable edits and shell commands in a trusted checkout.
- **Keep the conversation.** Resume a session, fork an experiment or export a branch to HTML.
- **Bring a model.** Use a hosted account, Ollama or an OpenAI-compatible endpoint. The bundled [catalog](docs/guide.md#model-catalog) has 1,695 chat models across 43 providers. Access depends on your account and the available adapters.

This is an independent Go port of [Pi](https://github.com/earendil-works/pi). See [compatibility and remaining gaps](docs/port.md) before migrating a project.

## Quick start

Download a [release archive](https://github.com/gonnafaraway/pi-go/releases/latest) for Windows, Linux or macOS on x64 (`amd64`) or ARM64. Extract it and put `pi` or `pi.exe` on your `PATH`. To build from a checkout with Go 1.26+, run `go install ./cmd/pi`.

Try these commands without a model key. The second reads the local catalog.

```sh
pi --version
pi --offline --list-models llama
```

With a running Ollama server and `qwen2.5-coder` installed, ask about a repository without enabling writes or a shell.

```sh
pi --provider ollama --model qwen2.5-coder --tools read,grep,find,ls \
  -p "Find the CLI entry point and trace one request to the model."
```

For a hosted model, set `OPENAI_API_KEY` and choose a model available to your account. Save the review, then ask a follow-up.

```sh
pi --provider openai --tools read,grep,find,ls --session review.jsonl -p "Where is input validated?"
pi --provider openai --tools read,grep,find,ls --session review.jsonl -p "Which edge cases lack tests?"
```

> [!IMPORTANT]
> In a trusted checkout, run `pi` for an interactive session. Default tools include shell execution and file writes. Commands inherit your environment and may run without confirmation. Files and tool output can reach your provider. Read the [trust and configuration guide](docs/guide.md#configuration-and-trust) before using project extensions or MCP servers.

## What changed in Go

A native process reduced the time spent starting a session and calling a tool. On a task dominated by a shell and the Go compiler, the difference was smaller.

| Task | Environment | Pi 1.10.0 | pi-go | Speedup |
|---|---|---:|---:|---:|
| Start, read a file, exit | Windows x64 | 367.65 ms | 40.05 ms | **9.18×** |
| Start, read a file, exit | Ubuntu x64 under WSL | 250.37 ms | 30.06 ms | **8.33×** |
| Run a failing Go test, edit, verify | Windows with PowerShell | 2,395.69 ms | 2,057.56 ms | **1.16×** |
| Run a failing Go test, edit, verify | Ubuntu under WSL with Bash | 518.69 ms | 306.09 ms | **1.69×** |

Medians of **11 fresh processes per CLI** after warm-up on one Ryzen 9 7900X. Both CLIs used the same local server with scripted replies. The runner verified the file contents and test outcomes. These measurements cover startup and tool execution, excluding hosted model latency and answer quality. [All samples, versions and commands](benchmarks/README.md#release-comparison).

Within pi-go, [restoring the selected model](benchmarks/README.md#session-selection) on a loaded 10,000-entry branch went from **1.09 ms to 30.76 µs**. Scanning backwards removed 5.04 MB of allocations per lookup. Building a [41-model picker](benchmarks/README.md#provider-list-refresh) took 45.24 µs after the latest refactor, down from 64.88 µs, with 45% fewer bytes allocated.

## Go API

Use a model you configure once and pass it to the agent with a tool set and journal. The following function keeps history in memory and only exposes file inspection tools.

```go
import (
    "context"

    pi "github.com/gonnafaraway/pi-go"
)

func review(ctx context.Context, model pi.Model, onEvent func(pi.Event)) error {
    log, history, err := pi.OpenSession("")
    if err != nil {
        return err
    }
    tools, err := pi.LocalTools("read,grep,find,ls")
    if err != nil {
        return err
    }
    agent := pi.New(model, tools, log, history)
    return agent.Prompt(ctx, "Find the entry point.", onEvent)
}
```

[Configure a model client](docs/guide.md#go-api) · [Run durable tasks](docs/guide.md#durable-go-sdk) · [Connect an MCP server](docs/guide.md#mcp-tools) · [Use RPC](docs/port.md#upstream-rpc-client-check)

## Compatibility

The original Pi client exercised **33 RPC commands** against both CLIs. Six HTTP authentication scenarios match the original MCP transport, including a rejected refresh and requests for additional permissions. A [round-trip fixture](benchmarks/README.md#session-interoperability) covers **11 session entry types**. The terminal recognizes **90 keybinding actions** and supports clickable Markdown links, hardware cursors and adjustable scrolling. [Durable tasks](docs/guide.md#durable-go-sdk) save a result and notify a waiting task in a single transaction. A wait on multiple signals remembers which one won across restarts. [Navigation hooks](docs/port.md#session-navigation) let an extension veto a session change or summarize a branch locally. Keep separate copies of your session logs. Extension APIs, desktop features and provider-specific behavior still differ from upstream.

## Contributing

Start with the [development guide](CONTRIBUTING.md) and [open compatibility work](docs/port.md). A small transcript, failing test or reproducible benchmark makes a useful contribution. Remove credentials, private paths and conversation content before sharing fixtures.

[MIT license](LICENSE) · Based on [earendil-works/pi](https://github.com/earendil-works/pi).
