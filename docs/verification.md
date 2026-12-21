# Verifying pi-go v0.6.1

Start in a trusted checkout. The [README demo](../README.md#see-it-run) needs Go 1.26+ and Node.js 22+. It runs a real edit and two tests in a disposable project. A local server supplies fixed model replies. No provider account is used.

```sh
node benchmarks/cli.mjs --demo
go test -count=1 -run 'TestReviewSession|TestModelDiscovery' -v ./sdk/agent
```

The first line from the demo reports the broken test. Expect a successful exit and `PASS  catalog, notes, JSONL, HTML and RPC` at the end. The Go tests cover tool permissions, transient progress, model discovery and reopening a saved session through the public SDK.

## One entry point

Run `go test ./internal/app ./internal/acceptance` to check option routing and full sessions. The default opens the terminal. On Windows, `pi --desktop --pi dev` opens the dev profile and starts an embedded server if the local command channel is missing. The help commands work on every platform and do not open a window or start Docker.

```sh
pi --desktop --help
pi env --help
pi evals --help
```

## SDK migration checks

The v0.3.0 migration check compared all 12 Go packages with v0.2.0 after mapping their import paths. All 196 exported type names, 67 function signatures, 27 variables and 18 constants were present. The v0.6.0 check also built a separate consumer module that imported all 14 SDK packages and exercised a read-only tool set, a durable conversation, a generic signal, model lookup, validation and Chord storage. The former import paths are intentionally absent.

Run `go test ./internal/architecture ./sdk/...` to check entry points, forwarding functions and SDK contracts. The full suite includes the internal package tests.

## Live optimization checks

The [90-trial comparison](../benchmarks/live-results.md) measures the three released clients with the same external observer. Six additional client launches test a specific Code Mode program. The tagged Go probes cover behavior that needs controlled state or a host application. They use the v0.6.0 implementation, which is unchanged in v0.6.1. A passing protocol check establishes the client behavior under the stated conditions. It cannot establish the effect of an individual optimization on model quality or latency.

| # | Optimization | Evidence and scope |
|---:|---|---|
| 1 | Desktop session reuse | The embedded workspace made two live turns over one WebSocket and opened a fresh connection after reset on both models. A local bridge supplied the Codex framing. |
| 2 | Provider cache hints | Observed stable OpenAI keys and Anthropic ephemeral hints on the outgoing requests. The repeated local Messages request reported 40 cached prompt tokens on each model. This measures local KV reuse. |
| 3 | Incremental history | Each second request sent its previous response ID and a single new input. The bridge restored the earlier exchange before local inference. |
| 4 | Independent reads | The `pair` workload required two correct reads. All three clients passed all six trials. External event timings include dispatch costs. The scheduler test checks the write barrier separately. |
| 5 | Dependency order | The [tool pipeline](../internal/acceptance/live_tools_test.go) reads two files with model-generated text and waits for both before a third read. The [scheduler tests](../internal/usecase/plan/plan_test.go) also cover cycles and failure. |
| 6 | Code Mode batches | In [six additional runs](../benchmarks/live-batch-0.6.1.jsonl) only Go 0.6.0 with Qwen3 1.7B executed the exact requested script successfully. Its final answer added prose, so all six failed the strict task check. |
| 7 | Deferred tool search | A generated search term matched the requested namespace in a controlled two-server catalog. No external MCP service was used. |
| 8 | Tool examples | Both examples were verified in the tool descriptions sent to a live model. The probe checks delivery without attributing an accuracy increase to the examples. |
| 9 | Argument validation | The same pipeline rejected an injected blank file path before a read. |
| 10 | Automatic verification | After real answers, fixed, operator-selected verifier exits 0 and 7 produced passing and failing task reports. The test removes shell tools from the model request. This is a check of exit handling. |
| 11 | Read cache | The batch repeated a text read, then replaced the file with different, equal-length content. The next read returned the new text. The [cache benchmark](../benchmarks/README.md#repeated-text-reads) measures the rendering path separately. |
| 12 | Complexity routing | A short prompt went to Qwen3 0.6B. An input with 101 line breaks selected 1.7B. A final short prompt returned to 0.6B. |
| 13 | Stream recovery | After the first text delta the adapter interrupted the response, assigned sequence numbers and replayed the boundary event on GET. The client reconstructed the answer once on both models. There was one GET and no duplicate POST per interrupted answer. |
| 14 | gRPC | Each model returned the expected answer through an A2A gRPC client on loopback. |
| 15 | A2A | Both models completed synchronous JSON-RPC text jobs. This exercises the 0.3 text profile. |
| 16 | JetStream | A real local broker delivered a job to each model and returned its recorded result. The ordinary SDK test covers failed worker redelivery. |
| 17 | Metrics | Verified the native reports with successful and failed verifiers. [External measurement](../benchmarks/README.md#live-local-models) gives identical observation boundaries to all three CLIs. |

To repeat the probes, start the two [dedicated servers](../benchmarks/README.md#recreate-the-run), set `PI_TEST_NATS_SERVER` to the executable below and run the following command from the source checkout. Keep the two servers idle during the timing comparison.

```sh
go test -tags livebench -race -count=1 -timeout=4m -v -run '^TestLive' ./internal/acceptance
```

The [protocol bridge](../internal/acceptance/live_protocol_test.go) directs requests to loopback without forwarding credentials. llama.cpp produces text and usage. The bridge supplies the WebSocket framing, retained history, cursors and controlled interruption. OpenAI and Anthropic infrastructure, provider cache policies, internet latency and billing were outside this test. The [worker probes](../internal/acceptance/live_workers_test.go) exercise real local transports. Their single-job timings include model warm-up effects and should not be used to rank protocols.

## Optimization checks

The offline demo also checks five model calls, four tool durations, a failing test, an independent post-edit verification, and the absence of a Pass^2 estimate for a single trial. Check the [metric definitions](guide.md#task-metrics) before comparing different runs.

```sh
go test -count=1 ./internal/usecase/plan ./internal/usecase/metrics ./internal/ui/cli
go test -count=1 -run 'TestWorkspaceShares|TestStoredPrefix|TestResumeBy|TestNoImplicit' ./internal/service/coding ./internal/integration/external/llm
go test -count=1 -v ./sdk/remote
```

Local HTTP and gRPC servers exercised A2A text requests. The JetStream test ran with a real local broker on both systems. The default OpenAI and Anthropic checks used request and event fixtures. They establish the wire behavior and replay rules. Cloud cache hit rates, provider billing and model quality still require live evaluation.

## What was exercised

These are representative passing tests from both runs, including Windows-specific cases. They cover one or more behaviors in each area. The [porting matrix](port.md) and [Russian checklist](parity-ru.md) track the remaining differences.

| # | Area | Behavior checked | Example test |
|---:|---|---|---|
| 1 | Sign-in | A local authorization flow exchanges and refreshes a code. | `TestAnthropicCopyCodeAndRefresh` |
| 2 | Models | Catalog lookup and search agree. Direct endpoints use the longest known provider name. | `TestModelDiscovery`, `TestDirectEndpointUsesLongestProviderName` |
| 3 | Extensions | Pi examples load in the Go host. Edited skills are reread on invocation. | `TestUpstreamExtensions`, `TestSkillExpansionReadsCurrentFile` |
| 4 | Terminal | The picker applies model and reasoning selections. Skill suggestions can be hidden. | `TestModelAndThinkingSelection`, `TestCompletion` |
| 5 | Settings | Settings merge without replacing a malformed user document. | `TestMergeSettings`, `TestPreserveInvalidDocument`, `TestSettingsRoundTrip` |
| 6 | Sessions | A damaged JSONL line leaves complete messages recoverable. Invalid branch structure still fails. | `TestInterruptedSession`, `TestInterruptedSessionRejectsBrokenStructure` |
| 7 | Concurrency | Tools can finish out of order while results stay in request order. | `TestOrderedParallelResults` |
| 8 | Recovery | Interrupted tools resume from their recorded state. | `TestInterruptedTool` |
| 9 | MCP | Changes in the server catalog reach extensions over a local event stream. | `TestCatalogChangeAcrossSSEAndExtensionLayers` |
| 10 | SSH | A local OpenSSH connection checks host keys and deployment behavior. | `TestOpenSSHLoopback`, `TestSSHDeployment` |
| 11 | Updates | All six archives are checked for program identity and recovery. | `TestReleaseArchives` |
| 12 | RPC | A client can read the published history during a model turn, abort a command and compact a session. | `TestQueueDuringStream`, `TestSessionErrors`, `TestAbortBash`, `TestRPCManualCompaction` |
| 13 | Evaluation and telemetry | Reports and rendered traces match reference data. | `TestUpstreamComparison`, `TestRenderUpstreamTrace` |
| 14 | Chord sync | Both conflicting edits survive a restart. Pi and Go exchange SQLite stores. | `TestBackupConflictSurvivesRestart`, `TestPiStoreInteroperability` |
| 15 | Desktop | Pi Roam commands cross the local channel. Windows checks WebView2 login, chat selection and tool reset. A fixture verifies streaming, cancellation, tool policy and reopening a journal. | `TestLocalChannel`, `TestSignInAcrossLaunches`, `TestEmbeddedWindow`, `TestEmbeddedWorkspace`, `TestCancelActiveRequest` |

## Reproduce the checks

A normal checkout can run the commands below. Integration tests skip missing prerequisites. Use `-v` to see skip reasons or `-json` for a machine-readable log. The race detector requires a supported C compiler.

```sh
go test -count=1 -timeout=4m -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
go test -count=1 -timeout=4m -covermode=atomic -coverpkg=github.com/gonnafaraway/pi-go/... -coverprofile=module.out ./...
go tool cover -func=module.out
go test -race -count=1 -timeout=4m ./...
```

The [results table](../README.md#test-results) uses Go 1.26.12 and Node.js 22.23.2. Each row counts top-level `pass` and `skip` events with a test name. Names containing `/` are counted separately as subtests. Packages without tests are excluded from the package count. Coverage is the total from `go tool cover`. The first run measures each package separately. The second instruments all module packages together, so a call from an SDK test into a repository counts toward that repository's coverage. Compare earlier releases with the first column. The race run is separate.

For the extended checks, use these inputs with absolute paths.

| Variable | Value used |
|---|---|
| `PI_TEST_PI_NPM` | A separate npm prefix with `@earendil-works/pi-coding-agent`, `@earendil-works/pi-agent-core` and `@earendil-works/pi-ai` at 1.10.0. |
| `PI_TEST_PI_SOURCE` | [Pi dadd9504](https://github.com/earendil-works/pi/tree/dadd95045c6902b9c05c4f19a0e35bd7c788c553) for coverage, SQLite, RPC and execution clients. Use [the previous checkout](https://github.com/earendil-works/pi/tree/b26feb748c83e678aecd1945bf9706cde0b2b278) for the race run and the older Chord reader. |
| `PI_TEST_RELEASE_DIR` | The directory containing [six release archives and SHA256SUMS](../CONTRIBUTING.md#release-verification). |
| `PI_TEST_RELEASE_TAG` | `v0.6.1` |
| `PI_TEST_NATS_SERVER` | Local `nats-server` 2.15.4 executable for the JetStream redelivery test. It starts with a temporary store on loopback. |
| `PI_TEST_WEBVIEW` | `1` on an interactive Windows desktop with WebView2 for the coverage run. Disabled for the race run. |

To repeat the client checks on Linux, set the source and npm variables above, using dadd9504. These commands start short-lived local processes.

```sh
go build -o ./pi ./cmd/pi
node --experimental-strip-types benchmarks/rpc-client.mjs "$PI_TEST_PI_SOURCE" ./pi "$PI_TEST_PI_NPM"
node --experimental-strip-types benchmarks/env-watch.mjs "$PI_TEST_PI_SOURCE" ./pi
node benchmarks/virtual-models.mjs "$PI_TEST_PI_NPM" ./pi
```

The original RPC client exercised all 33 command names on Windows and Ubuntu. It read a journal during a pending turn, checked invalid cursors, and verified the exact prompt built from a skill edited after startup. Process tests sent 5 MiB through a child, checked stderr and cancellation, and reconnected two readers to a surviving terminal. Pi and Go each reopened a conversation started by the other.

## Limits

- Windows skipped the standalone WebView2 helper and a symbolic link test that needs an OS privilege. The helper ran under its parent. A separate NTFS junction test verified that removing the junction preserves the target. Linux ran the symbolic link test.
- Default login and provider tests use local fixtures. The opt-in live tests use two local Qwen3 models. There were no paid API requests, live OAuth grants or live Ollama responses. Docker evaluation orchestration and report formatting were tested with fixtures. The Docker engine was unavailable.
- The x64 binaries ran on Windows and Ubuntu under WSL. macOS and ARM64 builds were checked through the cross-build and archive tests. They were not launched on native devices.
- [CLI timings](../benchmarks/README.md#current-cli-comparison) measure local startup and tools. They do not measure model quality or internet latency.
