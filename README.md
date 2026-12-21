![pi-go • Native coding agent and Go SDK](.github/hero.svg)

**pi-go** is a Go port of [Pi](https://github.com/earendil-works/pi). It reads your code, edits files and runs tests. Use it in the terminal, open a Windows desktop chat or embed the agent in a Go application.

[Download](https://github.com/gonnafaraway/pi-go/releases/latest) · [Benchmarks](#benchmarks) · [Go SDK](#go-sdk)

## Quick start

[Download the binary](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.2) for Windows, Linux or macOS. Extract it, put `pi` on your `PATH` and run `pi` in a trusted project. Use `/login` to connect a provider or choose a running local model with `--provider ollama --model <name>`.

```sh
pi                   # Terminal chat
pi --desktop         # Windows desktop
pi --tools read,grep,find,ls -p "Where does the HTTP server start?"
git diff | pi --no-tools -p "Review this patch for bugs"
```

By default the agent can edit files and run shell commands. Use `pi --help` to see all options.

## See it run

This offline demo uses scripted model replies and runs real Go tests. Run it from a checkout with Go 1.26+ and Node.js 22+.

```console
$ node internal/acceptance/testdata/cli.mjs --demo
FAIL  TestSum (incorrect sum)
read  sum.go
edit  sum.go
PASS  TestSum
Fixed sum.go. TestSum passes.
PASS  metrics: 5 model calls, 4 tools, 1 verified repair
PASS  catalog, notes, JSONL, HTML and RPC
```

## Benchmarks

90 runs on Windows with local Qwen3 0.6B and 1.7B. A pass requires the exact answer and the right tools in order.

| Metric | Pi 1.10.0 | pi-go 0.6.1 | pi-go 0.6.2 |
|---|---:|---:|---:|
| Tasks passed | 21/30 | 19/30 | **26/30** |
| Correct tool calls | 21/24 | 19/24 | **24/24** |
| Median time | 2.56 s | **2.13 s** | 2.25 s |
| Median peak client memory | 103.7 MiB | **29.1 MiB** | 29.3 MiB |

v0.6.2 solved seven more tasks than v0.6.1 and took 122 ms longer at the median. [Full results and separate Code Mode tests](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.2)

## Go SDK

```sh
go get github.com/gonnafaraway/pi-go/sdk/agent@v0.6.2
```

Pass a configured `pi.Client` and an event handler to start a read-only session.

```go
package review

import (
    "context"

    pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

func Review(ctx context.Context, model pi.Model, emit func(pi.Event)) error {
    log, history, err := pi.OpenSession("")
    if err != nil {
        return err
    }
    tools, err := pi.LocalTools("read,grep,find,ls")
    if err != nil {
        return err
    }
    chat := pi.New(model, tools, log, history)
    return chat.Prompt(ctx, "Find the entry point.", emit)
}
```

[Contributing](CONTRIBUTING.md) · [MIT license](LICENSE)
