# Port status

Source baseline [earendil-works/pi b26feb7](https://github.com/earendil-works/pi/tree/b26feb748c83e678aecd1945bf9706cde0b2b278). Architecture baseline [go-arch-template a1ba078](https://github.com/gonnafaraway/go-arch-template/tree/a1ba078d855574309d3c1d6f381fca5c6549eddd).

| Area | Implemented | Remaining |
|---|---|---|
| AI | Streaming OpenAI Responses, Chat Completions, Anthropic Messages and Google Gemini GenerateContent, image input, token usage, OpenAI reasoning effort, tool argument assembly, limited retries for 429 and 5xx | OAuth, native adapters for other providers, cost calculation, full thinking replay, queued images, full model catalog |
| Agent | Manual and threshold-based compaction between prompts, steering and follow-up queues, context cancellation, parallel read-only batches with ordered results, result feedback and events, injectable Go interfaces | Parallel scheduling of side-effecting tools, compaction within a running turn |
| Coding agent | Text REPL, print, JSON events, handlers for all 33 upstream RPC command names (partial protocol compatibility), discovered Markdown commands and skills, layered settings and trust decisions, ancestor context files, standalone HTML export | Full extension API, package manager, persistent trust editor, settings UI |
| Tools | Image reads up to 12 MiB, bounded text reads, exact and fuzzy Unicode multi-edit, mixed newline preservation, Bash and PowerShell output spill files, ls, find, grep with Git ignore filtering | Automatic image resizing, ignore handling outside Git, full diff formatting |
| Sessions | Append-only JSONL, v3-style headers and parent links, tree inspection, incremental entries, names, switching, fork and clone, replay of summary entries | Full interchange, migration, interactive branch selection, extension metadata projection |
| TUI | Full-screen multiline editor, scrolling, history, steering, cancellation, model and session commands, tool toggle, regular fallback | Original component API, configurable chords, themes, inline Markdown and image rendering |
| MCP | Stdio and Streamable HTTP, JSON/SSE replies, session negotiation, paginated tool and resource discovery, direct calls and text resources | Stateless protocol, OAuth, binary resources, reconnection, dynamic tool discovery |
| Other packages | CLI options, Go types and integration tests cover parts of env, schema and eval needs | Codemode, durable workflows, telemetry, upstream evaluation framework and desktop applications |

Additional providers use compatibility endpoints. Presets are examples. Tests exercise local HTTP fixtures and files without paid API calls. External model availability and behavior vary.

## Protocol boundaries

RPC commands are `prompt`, `steer`, `follow_up`, `set_steering_mode`, `set_follow_up_mode`, `clear_queue`, `abort`, `get_state`, `get_messages` and `get_last_assistant_text`. Model and context commands include `get_available_models`, `set_model`, `cycle_model`, `get_available_thinking_levels`, `set_thinking_level`, `cycle_thinking_level`, `set_auto_retry`, `get_commands`, `compact` and `set_auto_compaction`. Model lists include the initial model and configured presets. Supported reasoning levels depend on the endpoint and the selected model. Token counts are available via `get_session_stats` when a provider reports usage. Session commands include `get_entries`, `get_tree`, `get_fork_messages`, `fork`, `clone`, `new_session`, `switch_session`, `set_session_name` and `export_html`. Each request is one JSON object with `type` and optional string `id`. A prompt also needs `message`. During streaming, pass streamingBehavior steer or followUp to queue a prompt. One active turn per process. JSON events are Go-specific and do not implement every field of the TypeScript protocol. Tool argument fragments are collected before executing any calls. A conversation stops after 64 model requests per prompt. `bash` requires the Bash tool to be enabled and an idle conversation. It records output as a user message unless excludeFromContext is set. `abort_bash` cancels a running shell request. `abort_retry` cancels the current provider retry delay. The command inventory is compared with the switch in the pinned upstream rpc-mode.ts. Matching command names does not imply matching event shapes, command concurrency, model metadata, stats, or extension UI behavior.

Use separate session files from upstream Pi. This implementation writes its own message subset. Existing Pi entries can contain unsupported content. Never share a log between concurrent writers.

## Dependency direction

`cmd/pi` calls `internal/api/app`. The app builds transports, provider and filesystem adapters, session storage and the chat use case. `internal/api/usecase/chat` owns its model, tools and journal interfaces and depends only on the domain and standard library. `internal/api/domain/agent` contains provider-neutral messages. The public module re-exports these types for embedding. This adapts the template to a local executable, omitting unused databases and HTTP service infrastructure. The minimum Go version is 1.26, matching the development toolchain.
