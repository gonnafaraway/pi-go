![pi-go • Native coding agent and Go SDK](docs/assets/hero.svg)

<p align="center">
  <a href="https://github.com/gonnafaraway/pi-go/releases/latest"><strong>Download</strong></a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#see-it-run">Demo</a> ·
  <a href="#measure-a-coding-task">Metrics</a> ·
  <a href="#test-results">Tests</a> ·
  <a href="#live-model-comparison">Live benchmarks</a> ·
  <a href="docs/guide.md">Guide</a> ·
  <a href="#go-api">Go SDK</a> ·
  <a href="docs/parity-ru.md">Статус на русском</a>
</p>

**pi-go** lets a model read your code, make edits and run tests from a terminal. You can also embed the same agent loop in a Go application or drive it through JSON and RPC. A single native executable runs the terminal, RPC and the Windows desktop client without Node.js.

- **Control image sharing.** Block image attachments and tool results from reaching the chat model while keeping pictures in your local session. See [image settings](docs/guide.md).
- **Choose the tools.** Start with a read-only review, then enable edits and shell commands in a trusted checkout.
- **Keep the conversation.** Resume a session, fork an experiment or export a branch to HTML.
- **Add a command.** The [notes extension](examples/extensions/notes.ts) runs unchanged in Pi and pi-go. It saves branch notes without calling a model.
- **Bring a model.** Use a hosted account, Ollama or an OpenAI-compatible endpoint. The bundled [catalog](docs/guide.md#model-catalog) has 1,695 chat models across 43 providers. Access depends on your account and the available adapters.

This is an independent Go port of [Pi](https://github.com/earendil-works/pi). See [compatibility and remaining gaps](docs/port.md) before migrating a project.

## Quick start

Download [pi-go v0.6.1](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.1) for Windows, Linux or macOS on x64 or ARM64. Extract the archive and put `pi` or `pi.exe` on your `PATH`. From a checkout with Go 1.26+, run `go install ./cmd/pi` instead.

### Choose a mode

| Run | What opens |
|---|---|
| `pi` | A conversation in your terminal. Use `-p` for a single reply. |
| `pi --desktop` | A [Windows chat window](docs/guide.md#pi-roam-desktop-client). It connects to a running Pi Roam or starts a private server in the same process. Requires WebView2. |
| `pi --mode rpc` | A JSON request stream over stdin and stdout for an editor or script. |
| `pi evals --help` or `pi env --help` | Options for paired Docker evaluations or the execution service. |

**Pick up a previous chat.** Run `pi --desktop` in a trusted project, select a conversation from the chat menu and choose a configured model or use your default. The embedded window starts its own local server when needed. Switching chats turns tools off. Enabling them lets the model read files, change code and run commands with your permissions. A configured model is required for replies.

The release binary can list models before you set up an account. These commands read local metadata. A zero in the context column means the catalog has no fixed context size for this model.

```console
$ pi --version
pi-go 0.6.1

$ pi --offline --list-models qwen2.5-coder
ollama    qwen2.5-coder    openai-completions    0    local
```

### See it run

**Watch a failing test turn green.** Run this from the source checkout with Go 1.26+ and Node.js 22+. The demo uses a temporary Go project and a loopback server that supplies the tool calls and final reply. The CLI reads and edits a real file and runs `go test` twice. No API key or npm install is required.

```console
$ node benchmarks/cli.mjs --demo
FAIL  TestSum (incorrect sum)
read  sum.go
edit  sum.go
PASS  TestSum
Fixed sum.go. TestSum passes.
PASS  metrics: 5 model calls, 4 tools, 1 verified repair
PASS  catalog, notes, JSONL, HTML and RPC
```

The first failure is intentional. The runner checks the test results and this exact change before it removes the temporary project.

```diff
-func sum(a, b int) int { return a - b }
+func sum(a, b int) int { return a + b }
```

From an extracted archive, use `node benchmarks/cli.mjs --demo ./pi` or `node benchmarks/cli.mjs --demo ./pi.exe`. Only the demo runner needs Node.js.

### Save a note and read it back

Run these commands from a trusted checkout or extracted archive with a fresh `review.jsonl`. The bundled [notes extension](examples/extensions/notes.ts) handles `/note` locally, so Ollama can stay stopped. The second process reads what the first saved.

```console
$ pi --offline --provider ollama -e ./examples/extensions/notes.ts --session review.jsonl -p "/note Check redirects before merging"
Note saved

$ pi --offline --provider ollama -e ./examples/extensions/notes.ts --session review.jsonl -p "/note"
Check redirects before merging
```

<details>
<summary><strong>Export the active branch</strong> · JSONL for replay, HTML for reading</summary>

The CLI prints the absolute output path. Your directory will differ.

```console
$ pi --offline --export review.jsonl branch.jsonl
/path/to/project/branch.jsonl
```

JSONL keeps the extension data. For a conversation with visible messages, use `pi --offline --export chat.jsonl chat.html`. Inspect exports for sensitive information before sharing them.

</details>

<details>
<summary><strong>Talk to the agent over RPC</strong> · one JSON object per line</summary>

Start an empty session. This example only asks for its current messages.

```sh
pi --offline --provider ollama --mode rpc --no-session
```

**Send** this line on standard input.

```json
{"id":"check","type":"get_messages"}
```

**Receive** the matching response on standard output.

```json
{"command":"get_messages","data":{"messages":[]},"id":"check","success":true,"type":"response"}
```

The request ID lets a client match a reply to its request. See the [RPC compatibility checks](docs/port.md#upstream-rpc-client-check).

</details>

### Review your own code

With Ollama running and `qwen2.5-coder` installed, ask a question with only file inspection tools enabled.

```sh
pi --provider ollama --model qwen2.5-coder --tools read,grep,find,ls -p "Find the CLI entry point and trace one request to the model."
```

For a hosted model, set `OPENAI_API_KEY` and choose a model available to your account. Reuse the session for follow-up questions. The reply depends on your code and model.

```sh
pi --provider openai --tools read,grep,find,ls --session chat.jsonl -p "Where is input validated?"
pi --provider openai --tools read,grep,find,ls --session chat.jsonl -p "Which edge cases lack tests?"
```

> [!IMPORTANT]
> In a trusted checkout, run `pi` for an interactive session. Default tools include shell execution and file writes. Commands inherit your environment and may run without confirmation. Files and tool output can reach your provider. Read the [trust and configuration guide](docs/guide.md#configuration-and-trust) before using project extensions or MCP servers.

For [verified updates](docs/guide.md), run `pi update --release`. One download updates all modes. Existing v0.3 installations can run the same command without extra flags.

## Measure a coding task

The [repair demo](#see-it-run) records **5 model calls**, **4 tool calls** and **1 verified fix**. It catches the initial test failure, applies an edit, then runs the project test again. A separate verifier checks the result before the task counts as successful.

With a configured model in a trusted checkout, choose a task ID and a check you can repeat. The shell can run project code. Use `powershell` in place of `bash` on Windows.

```sh
pi -p --tools read,edit,bash --task-id sum --metrics runs.jsonl --verify-command "go test ./..." "Fix TestSum"
pi metrics --k 2 runs.jsonl
```

| Question | Measurement |
|---|---|
| When did the answer start and finish? | First visible text, time per output token, tokens per second and end-to-end time |
| Where did time and money go? | Tool durations, model calls, tokens, cache reads, cost per verified success and peak process memory |
| Can it repeat the result? | Verified success rate, Pass^k, recovery rate and successful tool-name matches against `--expected-tools` |

Missing evidence produces `null`. Pass^2 requires two evaluated runs of the same task on independent copies. [Formulas and privacy](docs/guide.md#task-metrics) · [Provider caching and stream recovery](docs/guide.md#model-transport-options) · [Parallel reads](docs/guide.md#parallel-reads) · [A2A, gRPC and JetStream](docs/guide.md#remote-executors)

## Live model comparison

**Go 0.6.0 finished sooner than upstream Pi in all 12 matched successes without retries. Upstream Pi solved more tasks overall.** The median paired saving was 334 ms against Pi and 7.5 ms against Go 0.5.0. Against the previous Go release, 7 runs were faster and 5 were slower. This sample gives little evidence of a general speedup between Go versions.

We ran 90 fresh CLI processes on Windows with two local Qwen3 models, five tasks, three clients and three repetitions. The clients shared a CPU-only llama.cpp server for each model. Each run started with an empty model cache. The numbers below include failed tasks and the deliberate HTTP 503 test.

| Metric | Pi 1.10.0 | Go 0.5.0 | Go 0.6.0 |
|---|---:|---:|---:|
| Time to first text, median ms | 2673.5 | 2145.8 | 2173.1 |
| End to end, median ms | 2818.6 | 2260.8 | 2288.5 |
| Tool duration, median ms | 7.175 | 0.781 | 0.638 |
| Tool call accuracy | 87.5% | 75.0% | 75.0% |
| Verified successes / trials | 21 / 30 | 18 / 30 | 18 / 30 |
| Pass^3 | 70.0% | 60.0% | 60.0% |
| Recovery rate | 100.0% | 100.0% | 100.0% |
| Peak client working set, median MiB | 103.8 | 29.0 | 29.0 |

The difference in success rate came from **one task on one model**. With Qwen3 0.6B, Pi read the requested file in all three trials. Neither Go release issued a read on that task. On the repair prompt, every client included the target line but missed the strict answer or tool requirement. A response containing the right expression can still fail the test. The repair prompt asks for a proposed line of code. The [separate demo](#see-it-run) changes and tests a real file.

<details>
<summary>All measurements for the three clients</summary>

| Metric | Pi 1.10.0 | Go 0.5.0 | Go 0.6.0 |
|---|---:|---:|---:|
| Trials | 30 | 30 | 30 |
| Time to first text, median ms | 2673.5 | 2145.8 | 2173.1 |
| Trials with visible text | 30 | 30 | 30 |
| End to end, median ms | 2818.6 | 2260.8 | 2288.5 |
| End to end, p95 ms | 6573.9 | 6448.8 | 6350.3 |
| Successful runs, median ms | 2710.9 | 2260.8 | 2288.5 |
| Common successes without retries | 12 | 12 | 12 |
| Common successes, median ms | 2150.1 | 1581.6 | 1580.2 |
| Server time per output token, ms | 34.23 | 35.44 | 35.21 |
| Server decode tokens/s | 29.22 | 28.21 | 28.40 |
| Tool duration, median ms | 7.175 | 0.781 | 0.638 |
| Model calls / HTTP requests | 45 / 51 | 42 / 48 | 42 / 48 |
| Prompt / output tokens | 15387 / 960 | 13983 / 876 | 13983 / 876 |
| Cached prompt tokens | 5844 | 4683 | 4683 |
| Cached share of input | 38.0% | 33.5% | 33.5% |
| Matched tool calls / positions | 21 / 24 | 18 / 24 | 18 / 24 |
| Tool call accuracy | 87.5% | 75.0% | 75.0% |
| Answer contains target text | 100.0% | 90.0% | 90.0% |
| Exact answer after trimming | 70.0% | 60.0% | 60.0% |
| Verified successes / trials | 21 / 30 | 18 / 30 | 18 / 30 |
| Task success rate | 70.0% | 60.0% | 60.0% |
| Pass^3 | 70.0% | 60.0% | 60.0% |
| Recovered / injected 503s | 6 / 6 | 6 / 6 | 6 / 6 |
| Recovery rate | 100.0% | 100.0% | 100.0% |
| Peak client working set, median MiB | 103.8 | 29.0 | 29.0 |
| Local provider fee per verified success | $0 | $0 | $0 |
| Total cost per verified success | Unknown | Unknown | Unknown |

</details>

[Per-model results and task breakdown](benchmarks/live-results.md) · [90 raw measurements](benchmarks/live-0.6.1.jsonl) · [Reproduce the comparison](benchmarks/README.md#live-local-models) · [17 optimization checks](docs/verification.md#live-optimization-checks)

A separate [Code Mode check](benchmarks/live-batch-0.6.1.jsonl) asked all three clients to run the same batch. Only Go 0.6.0 with Qwen3 1.7B executed the exact requested script successfully. It added extra text to the final answer. All six missed the strict task requirement.

The live suite used **local models only**. No paid inference API was called. Power use and hardware costs are unknown. The release adds measurement tooling and documentation. The measured Go binaries are the unmodified v0.5.0 and v0.6.0 releases.

## What changed in Go

A native process reduced the time spent starting a session and calling a tool. On a task dominated by a shell and the Go compiler, the difference was smaller.

| Task | Environment | Pi 1.10.0 | pi-go | Speedup |
|---|---|---:|---:|---:|
| Start, read a file, exit | Windows x64 | 441.37 ms | 55.53 ms | **7.95×** |
| Start, read a file, exit | Ubuntu x64 under WSL | 307.59 ms | 37.62 ms | **8.18×** |
| Run a failing Go test, edit, verify | Windows with PowerShell | 2,935.09 ms | 2,484.86 ms | **1.18×** |
| Run a failing Go test, edit, verify | Ubuntu under WSL with Bash | 639.45 ms | 396.12 ms | **1.61×** |

Compared with the [v0.5.0 measurements](benchmarks/README.md#previous-run-on-59a4d3c), the Go repair took **5.3% less time on Linux** and **1.9% more on Windows**. The Go file-read runs took 0.6% more time on Windows and 1.0% more on Linux. These are separate runs and small differences can reflect host load.

Medians for `849c9f6`, with **11 fresh processes per CLI** after warm-up on one Ryzen 9 7900X. Both CLIs used the same local server with scripted replies. The runner verified the file contents and test outcomes. These measurements cover startup and tool execution, excluding hosted model latency and answer quality. [All samples, versions and commands](benchmarks/README.md#current-cli-comparison).

### Where the Go code got faster

| Operation | Before | After | Memory impact |
|---|---:|---:|---|
| [Repeat a 36,750-byte text read on Windows](benchmarks/README.md#repeated-text-reads) | 192.67 µs | 101.07 µs | 22 → 4 allocations |
| [Repeat the same read on Ubuntu under WSL](benchmarks/README.md#repeated-text-reads) | 72.01 µs | 22.82 µs | 22 → 4 allocations |
| [Restore the model on a 10,000-entry branch](benchmarks/README.md#session-selection) | 1.09 ms | 30.76 µs | 5.04 MB less per lookup |
| [Build a 41-model picker](benchmarks/README.md#provider-list-refresh) | 64.88 µs | 45.24 µs | 45% fewer bytes allocated |
| [Filter 4,096 rows by 512 keys](benchmarks/README.md#chord-list-filter) | 8.54 ms | 86.99 µs | 27 KB more per scan for the index |

The repeated reads compare the uncached and cached paths in the same binary. The other microbenchmarks compare revisions of pi-go. In a separate [streaming Markdown test](benchmarks/README.md#streaming-markdown), reusing highlights for an unchanged Go block cut rendering time for 12 frames from **9.93 ms to 0.99 ms**.

## Go API

You can implement the [five agent interfaces](sdk/agent/contracts.go) in your own package. The terminal, RPC and embedded Windows chat share one [session factory](internal/service/coding/factory.go).

**Breaking change in v0.3.0.** All public Go packages now live under `github.com/gonnafaraway/pi-go/sdk`. Update your imports when upgrading. The module path and CLI commands stay the same.

```sh
go get github.com/gonnafaraway/pi-go/sdk/agent@v0.6.1
```

| Import in v0.2 | Import in v0.3 |
|---|---|
| `github.com/gonnafaraway/pi-go` | `pi "github.com/gonnafaraway/pi-go/sdk/agent"` |
| `…/durable`, `…/mcp` | `…/sdk/durable`, `…/sdk/mcp` |
| `…/env`, `…/evals`, `…/roam` | `…/sdk/env`, `…/sdk/evals`, `…/sdk/roam` |
| `…/schema`, `…/telemetry` | `…/sdk/schema`, `…/sdk/telemetry` |
| `…/chord/{delta,radius,replica,sqlite}` | `…/sdk/chord/{delta,radius,replica,sqlite}` |

The alias `pi` keeps calls such as `pi.New` unchanged. The SDK exposes types and forwards calls. The CLI uses [internal implementations](CONTRIBUTING.md#where-code-belongs) directly. v0.6.0 adds [`sdk/metrics`](sdk/metrics) for recording runs and [`sdk/remote`](sdk/remote) for connecting explicitly configured workers.

Use a model you configure once and pass it to the agent with a tool set and journal. The following function keeps history in memory and only exposes file inspection tools.

```go
import (
    "context"

    pi "github.com/gonnafaraway/pi-go/sdk/agent"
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

[Test this API](https://github.com/gonnafaraway/pi-go/blob/v0.6.1/sdk/agent/agent_test.go) · [Configure a model client](docs/guide.md#go-api) · [Run durable tasks](docs/guide.md#durable-go-sdk) · [Connect an MCP server](docs/guide.md#mcp-tools) · [Use RPC](docs/port.md#upstream-rpc-client-check)

## Test results

For v0.6.1 the default Go suite passed on Windows and Ubuntu under WSL. The [live probes](docs/verification.md#live-optimization-checks) also passed the race detector on Windows. The coverage table below is the v0.6.0 reference run.

Local checks for [v0.6.0](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.0) used Go 1.26.12 on x64. Both systems passed the [repair demo](#see-it-run), the original Pi client's **33 RPC commands** and the separate race-detector run.

| Environment | Packages with tests | Passed | Subtests passed | Skipped | Package coverage | Module coverage |
|---|---:|---:|---:|---:|---:|---:|
| Windows | 59 | 678 | 187 | 2 | 69.7% | **83.0%** |
| Ubuntu under WSL | 59 | 671 | 190 | 0 | 70.0% | **83.3%** |

Package coverage counts statements exercised by tests of the same package. Module coverage also counts calls across packages, including SDK tests exercising internal implementations. The two coverage runs had identical pass and skip counts. Compared with v0.5.0, both systems passed 19 more top-level tests. Module coverage increased by 0.1 percentage points on Windows and 0.5 on Linux. Both runs exercised the [remote SDK](sdk/remote/remote_test.go) against local HTTP, gRPC and JetStream servers.

Counts come from one uncached run per system. The **Passed** column includes top-level tests and fuzz seed runners. Subtests are separate. On Windows, the WebView2 child helper runs through its parent test, and creating a symbolic link required a missing privilege. The NTFS junction test passed.

Model and login tests use local responses. This run did not use live accounts, a running Ollama server or a Docker evaluation. macOS and ARM64 were cross-built and inspected. See [checks for all 15 areas](docs/verification.md) for reproduction steps and limits.

## Compatibility

<details>
<summary><strong>Explore the compatibility checks</strong> · models, sessions, tools, terminals, RPC and more</summary>

| Area | Verified behavior |
|---|---|
| [Interrupted updates](internal/integration/local/packages/recovery_test.go) | **6 recovery scenarios** with Windows release binaries, including a missing executable, a changed backup and loss or truncation of one journal copy. |
| [SSH key rotation](internal/handlers/execution/ssh_loopback_test.go) | OpenSSH refused a changed key until the previous pin was explicitly removed. Concurrent updates preserved **10 of 10 host keys**. |
| [Model catalogs](docs/guide.md#model-catalog) | Go and Pi agreed on **8 configured models**. Catalog updates crossed both ways. Go rejected stale writes and kept Radius recommendations out of the disk cache. |
| [Accounts](docs/guide.md) | **10 provider sign-in flows**. Local fixtures cover the ChatGPT callback, client registration, token scope and refresh. |
| [RPC](docs/port.md#upstream-rpc-client-check) | On Windows and Ubuntu, Pi's client checked **33 commands**, all **8 built-in tool schemas** and the conversation retained after compaction. RPC and terminal tests cover startup dialogs and cancellation during session changes. Reload tests cover three dialog types and draft preservation. The Windows trust dialog passed **18 consecutive race-detector runs** with Cyrillic and emoji input. The Linux PTY exercised the same three dialogs. |
| [Session replay](benchmarks/rpc-client.mjs) | **56 RPC response comparisons** across **8 journals** matched Pi after normalizing paths, ports, new IDs and timestamps. Cases include hidden reasoning, tool calls, partial output and cancellation. |
| [Jev router](internal/service/coding/model_requests_test.go) | Pi's **unmodified TypeScript extension** chose Sol for a complex task, stayed on Sol after an unsuccessful edit, switched to Luna after a write and used Terra when classification failed. Local provider fixtures only. |
| [Virtual models](benchmarks/virtual-models.mjs) | **4 cross-runtime handoffs** with Pi 1.10.0 on Windows and Ubuntu. Both clients restored the router, switched providers after a tool call and kept one selection in the journal. |
| [Extension resources](docs/guide.md#extensions) | Pi's unmodified `dynamic-resources` example loaded **3 resource types** at startup and after `/reload`. The client received identical command metadata for its prompt and skill. The terminal selected its theme by name. |
| [Reasoning budgets](benchmarks/thinking-budgets.mjs) | Pi AI and Go agreed on **42 combinations** of reasoning effort, custom budgets and remaining context. |
| [Strict tool calls](benchmarks/strict-schema.mjs) | Pi AI and Go agreed on **38 schemas**. Local Anthropic and Bedrock fixtures verified that retries preserve required constraints. |
| [MCP in scripts](internal/integration/external/mcp/startup_test.go) | **6 lookups** found a server during startup, including a computed tool name, a namespace search and enumeration. Cancellation and tool exclusions were checked separately. |
| [MCP](docs/guide.md#mcp-tools) | **44 server configuration decisions**, **6 authentication scenarios** and **7 output fixtures** matched Pi. The fullscreen client starts servers concurrently with a shared **10 s** first-prompt deadline for direct tools. Six simultaneous HTTP 401 responses triggered one refresh. A **7-turn chat** picked up sign-in, account replacement and sign-out from a separate Pi process. The other server initialized once. In one four-call response, an extension replaced an MCP server and removed it before the last call. |
| [Live write previews](benchmarks/README.md#streaming-markdown) | The terminal matched Pi's path and file content at **264 points** in four streamed calls, including incomplete escapes and Unicode. |
| [Long responses](docs/guide.md#responses-and-attachments) | A simulated response with four-minute gaps passed the five-minute idle limit across **12 minutes of network time**. The same test suite catches stalled headers and bodies. |
| [Evaluations](internal/usecase/evals/testdata/report.txt) | Text and JSON reports match Pi fixtures for three evaluation sets, including missing and duplicate observations. |
| [Sessions](benchmarks/README.md#session-interoperability) | A two-way fixture covers **11 entry types**. Extensions can [veto a switch or supply a branch summary](docs/port.md#session-navigation). |
| [SQLite store](benchmarks/chord-store.mjs) | Each implementation created a real database and reopened the other’s file. Go upgraded schemas 1–3 to 4, kept outbox metadata and rejected future versions. An older Pi schema reader rejected a v4 file. |
| [Chord table reads](benchmarks/chord-page.mjs) | **24 pages** matched Pi's SQLite rows and cursors in both directions. **35 string replacements** matched SQLite for Unicode, embedded zero bytes and NULL. |
| [Chord sync](docs/guide.md#chord-document-and-table-synchronization) | Go and Pi read each other's folder backups on Windows and Linux. **30 recovery plans, 14 upload scenarios and 6 retry schedules** matched, including lost acknowledgements and conflicts. The Radius adapter matched **25 HTTP exchanges** with Pi Roam on a local server. Conflicting edits survived a restart in separate backups. |
| [Process pipes](docs/guide.md#process-pipes) | Pi's original client round-tripped **5 MiB** of binary input on Windows and Linux with separate stderr, ordered EOF and cancellation. |
| [Persistent terminals](docs/guide.md#interactive-terminals) | Pi's client reconnected after daemon exit on **Windows and Linux**. Two readers followed the same process, with up to **4 MiB** of replay per terminal. |
| [Terminal](docs/guide.md) | **90 keybinding actions**, drag-to-copy, a draggable scrollbar, clickable Markdown links and file previews with all **62 path-to-language mappings** from Pi. |
| [Pi Roam commands](benchmarks/roam-channel.mjs) | **8 client/server pairings** tested Go against both the current Pi Roam and legacy P4 protocols in both directions on Windows and Ubuntu, including plugin errors and unknown commands. |
| [RPC during a reply](benchmarks/rpc-client.mjs) | Pi and Go both served entries, the session tree and forkable messages during a pending model request. The client also checked an empty tail and an unknown entry ID. |
| [Skills](internal/service/resources/metadata_test.go) | The test edited `SKILL.md` after startup. Both agents used the updated body and preserved a literal `$1` in the arguments. |
| [Built-in desktop chat](internal/ui/desktop/host_test.go) | WebView2 opened a new chat and restored an earlier conversation with tools off. Local API checks cover model suggestions, exact session IDs, login, cancellation and duplicate writers. |
| [Pi Roam for Windows](docs/guide.md) | **11 WebView2 launches** across three isolated profiles tested saved sign-in, renewal, denied links and redirects. |
| [Live task progress](sdk/durable/progress_test.go) | **3 transient updates** from a model and tool reached the listener. A failing listener produced one report. No streamed content or receipt appeared in telemetry or conversation history. |
| [Durable tasks](docs/guide.md#durable-go-sdk) | [1,000 suspended conversations](internal/service/durable/scheduler_test.go) held **0 active workers**. One matching signal resumed one conversation. Both SQLite and JSONL restored [versioned tasks](sdk/durable/tasks_test.go) and [interrupted tools](sdk/durable/tool_state_test.go) with **1 original execution** and **1 receipt lookup** per store. |

</details>

Keep separate copies of your session logs. Extension APIs, desktop features and provider-specific behavior still differ from upstream. See the [full compatibility matrix](docs/port.md).

## Contributing

Start with the [development guide](CONTRIBUTING.md) and [open compatibility work](docs/port.md). A small transcript, failing test or reproducible benchmark makes a useful contribution. Remove credentials, private paths and conversation content before sharing fixtures.

[MIT license](LICENSE) · Based on [earendil-works/pi](https://github.com/earendil-works/pi).
