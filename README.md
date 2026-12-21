![pi-go • Native coding agent and Go SDK](.github/hero.svg)

**pi-go** is a Go port of [Pi](https://github.com/earendil-works/pi). It reads your code, edits files and runs tests. Use it in the terminal, open a Windows desktop chat or embed the agent in a Go application.

[Download](https://github.com/gonnafaraway/pi-go/releases/latest) · [Benchmarks](#benchmarks) · [Go SDK](#go-sdk)

## Quick start

[Download the binary](https://github.com/gonnafaraway/pi-go/releases/latest) for Windows, Linux or macOS. Extract it, put `pi` on your `PATH` and run `pi` in a trusted project. Use `/login` to connect a provider or choose a running local model with `--provider ollama --model <name>`.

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

**pi-go 0.6.2 solved 5 more tasks than Pi 1.10.0 in 30 attempts** and matched all 24 expected tool calls.

![pi-go 0.6.2 vs Pi 1.10.0. Median peak client memory fell from 103.7 to 29.3 MiB and median tool call time from 5.443 to 0.721 ms.](.github/benchmarks.svg)

| Metric | Pi 1.10.0 | pi-go 0.6.1 | pi-go 0.6.2 | vs. Pi |
|---|---:|---:|---:|---:|
| Tasks passed | 21/30 | 19/30 | **26/30** | +5 |
| Correct tool calls | 21/24 | 19/24 | **24/24** | +3 |
| Median time to first text | 2.46 s | 2.02 s | **2.16 s** | −12% |
| Median end-to-end time | 2.56 s | 2.13 s | **2.25 s** | −12% |

90 Windows runs using local Qwen3 0.6B and 1.7B. Each client tried five tasks three times per model. A pass required the exact answer and tool sequence. Compared with 0.6.1, pi-go 0.6.2 solved seven more tasks and took 122 ms longer at the median.

[Full results and Code Mode tests](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.2) · [Raw data and reproduction scripts](https://github.com/gonnafaraway/pi-go/releases/download/v0.6.2/pi-go_v0.6.2_measurements.zip)

## Go SDK

```sh
go get github.com/gonnafaraway/pi-go/sdk/agent@v0.6.3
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
