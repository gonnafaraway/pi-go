# pi-go guide

[Overview](../README.md) · [Compatibility](port.md) · [Development](../CONTRIBUTING.md)

- [Quick start](#quick-start)
- [Configuration](#configuration)
- [Interactive terminal](#interactive-terminal)
- [Model catalog](#model-catalog)
- [Context management](#context-management)
- [Responses and attachments](#responses-and-attachments)
- [Configuration and trust](#configuration-and-trust)
- [Telemetry](#telemetry)
- [Durable Go SDK](#durable-go-sdk)
- [Authentication](#authentication)
- [Packages](#packages)
- [Extensions](#extensions)
- [Execution environment](#execution-environment)
- [Chord document and table synchronization](#chord-document-and-table-synchronization)
- [Pi Roam desktop client](#pi-roam-desktop-client)
- [Code mode](#code-mode)
- [Tool schemas](#tool-schemas)
- [Evaluations](#evaluations)
- [MCP tools](#mcp-tools)
- [Go API](#go-api)

## Quick start

Go 1.26 or newer. Install from a release or build from a checkout.

```sh
go build -o pi ./cmd/pi
./pi --help
./pi --list-models
./pi --provider ollama --model qwen2.5-coder --no-tools -p "Explain Go interfaces"
```

The Ollama example needs a running local server with the model installed. For a hosted model, set `OPENAI_API_KEY`, `GEMINI_API_KEY` or `ANTHROPIC_API_KEY` in your environment. Choose a model available to your account.

```sh
pi --provider openai --tools read,grep,ls,find -p "Summarize this repository"
pi --provider google --no-tools -p "Explain Go contexts"
pi --provider anthropic --no-tools @README.md "Review the documentation"
pi --provider openai --session review.jsonl
pi --provider openai --session review.jsonl -p "What did we decide?"
pi --fork review.jsonl --name experiment -p "Explore another approach"
pi --export review.jsonl review.html
git diff | pi --no-tools --no-session -p "Review the patch"
pi --mode json -p "Inspect the failing tests"
```

**Run in trusted working directories only.** Default tools are `read,bash,edit,write`. The model may execute commands without prompting, access files outside the working directory and transmit tool results to the provider. Shell commands inherit your environment. For Windows with PowerShell use `--tools read,powershell,edit,write`. Pass `--no-tools --no-context-files --no-session` to disable tools, automatic AGENTS.md inclusion and local history. Explicit `@file` attachments are still sent.

## Configuration

- `PI_PROVIDER` and `PI_MODEL` set defaults. Flags override them. `--list-models [search]` searches the bundled catalog plus newer cached models. Configured providers normally recheck pi.dev after four hours. An authenticated Radius account instead requests `/v1/config` from its own gateway on each online refresh. The built-in OpenRouter integration also calls its own `/models/user` API on each online refresh. For catalog requests, only the default endpoint and `https://us.openrouter.ai/api/v1` accept the OpenRouter credential. Set `providers.openrouter.baseUrl` in `models.json` to the US endpoint to use it for both inference and account filtering. Regional account data is bound to the endpoint and a one-way key fingerprint. Other custom endpoints skip personalization. Full-screen sessions refresh in the background. Use `--offline` to skip network refresh. Print and RPC modes only read the cache. A catalog entry does not imply live availability. The last column indicates whether the provider has a configured adapter or only metadata.
- With no selected provider, model, key, API or endpoint, pi-go checks configured accounts in [Pi's provider order](../internal/usecase/model/initial.go). If several accounts are configured, set `--provider` to choose which service receives your prompts. A bare `--api-key` or `--base-url` keeps the OpenAI-compatible default.
- For an OpenAI-compatible endpoint use `--provider custom --base-url http://localhost:8000/v1 --model NAME`. Only `PI_API_KEY` or explicit `--api-key` is used for a custom URL. Prefer environment variables over command-line secrets.
- `--session-dir` or `PI_SESSION_DIR` overrides the default `~/.pi-go/sessions/<project>`. `-c` continues the most recently modified JSONL with a session header in that directory. Pi-go skips malformed JSON lines when indexing or reading a session, including an incomplete final write. Opening a session leaves the original bytes intact. The next append starts a fresh line. Unknown parent IDs, duplicate IDs and invalid message structures still stop loading. Session files contain prompts, replies and tool results in plaintext. Only resume trusted sessions. Their saved system instructions can affect later model requests. Opening v1 or v2 logs for export leaves them unchanged. Continuing a legacy file writes to a new v3 sibling.
- `--prompt-template path/to/prompts` loads Markdown commands such as `/review`. `--skill path/to/skills` enables `/skill:NAME`. Place options before the prompt. Quote a complete command if its arguments contain spaces. A skill reads its Markdown file at invocation time. Set `"enableSkillCommands": false` in `settings.json` or turn off **Suggest skill commands** in `/settings` to hide the suggestions. You can still enter `/skill:NAME` directly.
- Interactive commands include `/history`, `/session` and `/quit`. Use `--mode rpc` for JSON Lines on stdin and stdout. The [paired RPC test](port.md#upstream-rpc-client-check) exercises all **33 command names** through Pi's TypeScript client against both Pi 1.10.0 and Go. It checks selected outputs and events, including live Bash output and cancellation. RPC journals include system instructions, project context and tool definitions from the first accepted prompt. Treat these files as private. Pass `--no-session` to keep a run in memory.

## Interactive terminal

The fullscreen terminal saves four additional preferences through `/settings`.

| Setting | Default | Behavior |
| --- | --- | --- |
| `fullscreenScrollbar` | `auto` | Scrolling reveals the bar for one second. Drag the thumb or click the track. `always` reserves one column and `hidden` removes the bar. |
| `fullscreenCopyOnSelect` | `true` | Drag across transcript text to copy on release. When disabled, select and press Ctrl+C to copy. Clipboard access uses the same local or OSC 52 path as `/copy`. |
| `fullscreenExitOutput` | `transcript` | The normal terminal receives the visible conversation text on exit. Choose `resume-hint` to print only the command for reopening a saved session. Drafts and dialogs are omitted. |
| `terminal.showTerminalProgress` | `false` | Requests an indeterminate progress bar during work on terminals that support it. |

After a live compaction the notice above retained messages shows the pre-compaction token count. The summary follows those messages. Open `/tree` to see the full history.

The transcript renders headings, nested lists, checkboxes, tables, quotations, links, emphasis and fenced code. On terminals with hyperlink support, Markdown links open through OSC 8. Set `terminal.hyperlinks` to `true`, `false` or `"auto"`. Automatic detection honors `PI_HYPERLINKS=1` and `PI_HYPERLINKS=0`. Unknown terminals, screen and tmux default to visible URLs. Set `markdown.showLinkUrls` to keep URLs visible even for clickable links. `markdown.codeBlockIndent` defaults to two spaces and accepts an empty string. Markdown image references show their label. The terminal never fetches a remote image from a Markdown link. Attached PNG, JPEG, GIF and WebP images use terminal graphics when available. Bubble Tea detects Kitty, iTerm2 and Sixel support and falls back to Unicode half-blocks. The viewport decodes images only while visible, clips them to the transcript and releases offscreen pixels. Search uses text markers. The protocol tests inspect all four output formats in memory. The default width is 60 cells. Change `terminal.showImages` and `terminal.imageWidthCells` in `settings.json` or use `/settings`. The renderer limits previews to 100 columns and 20 rows and shows a placeholder for invalid or oversized images.

Use `--models 'openai/gpt-*:low,google/gemini-*:high'` or the `enabledModels` settings array to scope model cycling. Ctrl+P moves forward and Ctrl+Shift+P moves back in full-screen mode. The RPC command `cycle_model` uses the same order. An explicit `--model` wins at startup. Exact IDs, including bracketed names, take precedence over patterns. Use `provider/id` to disambiguate a shared ID. For nested IDs such as `openrouter/team/model` use `openrouter/**`. If a custom model is unknown and `--thinking` is explicit, a suffix such as `:high` remains part of its ID.

The full-screen editor supports `Ctrl+-` to undo, `Ctrl+Y` to insert the latest cut and `Alt+Y` to rotate through earlier cuts. Use `Ctrl+]` or `Ctrl+Alt+]` followed by a character to jump forward or backward. Editor and picker shortcuts are configurable separately with `tui.editor.*` and `tui.select.*` in `keybindings.json`. Use `/reload` to apply changes.

In full-screen mode use `--use-theme dark`, `--use-theme light/dark` or `/theme my-theme`. Custom JSON files belong under `<agent-dir>/themes`. Start with [the full dark palette](../internal/ui/tui/dark.json). The active custom file reloads after a valid save. Five colors have fallbacks, including scrollbar, search and maximum thinking colors. Other roles are required. The `theme` setting sets the default. The system theme uses ANSI colors. Automatic pairs use the terminal background when available and fall back to `COLORFGBG` or dark.

The Go key map recognizes **all 90 action names** in the pinned Pi source. The optional `TestUpstreamBindingNames` test checks the names against both original key maps when `PI_TEST_PI_SOURCE` points to that checkout. Terminal key reporting and platform behavior still vary.

In `/tree` use Ctrl+O to cycle through five filters, Ctrl+Left or Ctrl+Right to fold or navigate branches, Shift+L to edit a label and Shift+T to toggle its timestamp. Save the initial `treeFilterMode` in `/settings`. Ctrl+Up and Ctrl+Down jump between user prompts.

Ctrl+V pastes a clipboard image or text. On macOS, Finder file selections take priority. Pi-go inserts one path per line in a prompt and quotes paths in a `!` shell command. It reads file URLs through AppKit using the system `osascript` command. On Windows, Alt+V also works. The image reader uses Windows PowerShell, `pngpaste` on macOS, `wl-paste` on Wayland or `xclip` on X11. Delete the image marker before submitting to omit that attachment. Clipboard images are limited to 32 MiB before resizing.

Use `/hotkeys` to inspect active full-screen shortcuts and `/reload` to reread the theme and `<agent-dir>/keybindings.json`. Supported action names accept a key, a list of alternatives or an empty list to disable the shortcut. Ctrl+Shift+F (also Ctrl+F on Windows and WSL) searches the transcript. Enter and Shift+Enter move through matches. Escape returns to the draft.

Use `/scoped-models` to choose which models Ctrl+P cycles through. Enter toggles the highlighted model, Ctrl+P toggles its provider, Ctrl+A enables filtered matches and Ctrl+X clears them. Alt+Up and Alt+Down reorder a subset. With all or no models selected, cycling uses all available models. Changes apply to the session immediately. Ctrl+S writes the selection to your profile.

Use `/settings` to change automatic compaction, retries, thinking visibility, queue modes, theme, completion rows, image visibility, image width, double Escape, the hardware cursor, horizontal editor and output padding, wheel scrolling and link URLs. Set `showHardwareCursor` or use `PI_HARDWARE_CURSOR=1`. `editorPaddingX` accepts 0–3 cells, `outputPad` accepts 0 or 1 and `fullscreenWheelScrollLines` accepts `"auto"` or 1–100 lines. Enter cycles the selected value and saves it to the active user profile. Explicit CLI flags and trusted project settings can override these defaults at startup. Double Escape in an empty editor opens the session tree by default. Choose `fork` or `none` to change this.

Use `/resume` to browse saved sessions. By default forks appear beneath their parent, with the most recently active thread first. Ctrl+S cycles between threads, recent activity and search relevance. Ctrl+N filters to named sessions and Ctrl+P shows log paths. Search names, IDs, working directories and messages using words, quoted phrases or `re:pattern`.

In the default session store, Tab switches between the current project and all projects. Opening another project's history keeps tools in the current working directory. Ctrl+R renames a session. Ctrl+D requests **permanent deletion** of the selected JSONL file. Enter confirms and Esc cancels. The active session and files that changed after listing are protected.

Use `/changelog` for recent changes in the Go port. Run `/bug [description]` to write a ZIP under `bug-reports/` in the agent directory. It contains the description, runtime and model identifiers, session counts and failed turn IDs with timestamps and stop reasons. It excludes the transcript by default. `/bug --session [description]` also includes the active branch as raw JSONL, which can contain secrets, source files and command output. Review the archive before sharing it. This command never uploads data.

Use `/copy` or Ctrl+X to copy the last assistant reply. Ctrl+X prefers selected editor text. Remote terminals need OSC 52 support. Set `PI_CLIPBOARD_OSC52=1` to request it explicitly.

`/share gist` sends the current branch as HTML using an authenticated GitHub CLI. A secret gist is readable by anyone who has the link. `/share radius` sends the raw branch, system prompt and tool definitions to your Radius organization. The confirmation shows the selected gateway. OAuth refresh happens only after confirmation. Both formats may include private messages and tool output. Review them before confirming with Y. Press Esc to cancel. `/share` follows `sessionShareDestination` and defaults to Radius when its built-in account is configured, otherwise Gist. The client never switches services after confirmation. The upload adapters have been tested with simulated services.

Use `/export snapshot.jsonl` to save just the current branch or `pi --export original.jsonl snapshot.jsonl` from the command line. The default export format is HTML. In another profile, use `/import snapshot.jsonl` and press Y to confirm. Import keeps the ID and recorded working directory, runs tools in the current workspace, and refuses duplicate IDs. Existing exports are never overwritten. With `--no-session` the imported conversation stays in memory.

Type `@` to search project files or `/` to complete commands, including loaded skills, prompts and extension commands. Use ↑ and ↓ to select, Tab to insert and Esc to dismiss. The `tui.input.tab` binding is configurable. Directory completion continues under the chosen path. Use `/reload` to refresh the file index.

Run `pi` in a terminal to start the full-screen editor. Use `--tui-mode regular` for a line-oriented prompt. Piped input, print, JSON and RPC modes bypass the full-screen interface.

| Key | Action |
|---|---|
| Enter | Submit, or steer an active turn |
| Alt+Enter or Ctrl+Q on Windows and WSL | Send a follow-up after the current task |
| Alt+Up or Alt+Q on Windows and WSL | Restore queued messages before the current draft for editing |
| Shift+Enter or Ctrl+J | New line |
| Esc | Cancel generation or clear the editor |
| Up / Down | Recall single-line history |
| Page Up / Page Down | Scroll the conversation |
| Ctrl+G | Edit the draft in an external editor |
| Ctrl+S inside `/thinking` | Save the highlighted level as the profile default |
| Ctrl+O | Toggle tool output while idle |
| Ctrl+D | Exit when idle with an empty editor |

Ctrl+G uses `externalEditor` in the user or trusted project settings, then `VISUAL`, then `EDITOR`. The fallback is Notepad on Windows and nano on Unix. Quote paths containing spaces. Use a command that waits for the file to close, such as `code --wait`. The editor runs directly, with no shell expansion. Its temporary Markdown file is removed on return. A failed edit leaves the draft in place.

In the full-screen editor, submit `!command` to run a command and include its result in the conversation. `!!command` shows output without appending it to the session. Large outputs may still spill to temporary files. The first enabled shell in `--tools` is used. On Windows the local and pi-env Bash tools look for Git Bash before the WSL launcher. Configure an absolute `shellPath` and an optional `shellCommandPrefix` in user or trusted project settings for Bash. Use `--tools read,powershell,edit,write` for PowerShell. These commands run locally with your account permissions. Shell tools receive the current `PI_SESSION_ID`, `PI_SESSION_FILE` (when persisted), `PI_MODEL`, `PI_PROVIDER` and `PI_REASONING_LEVEL`. Esc cancels the shell process group. Model shell calls accept a positive timeout in seconds, including fractions. Without a timeout the command runs until completion or cancellation.

Use `--tools "read,grep,ls"` to select tools, or `--tools "-bash,+grep"` to modify the defaults. Modifiers require exact names. `--exclude-tools` takes precedence and accepts `*` patterns, including extension and MCP names. A list without an `mcp__` pattern normally keeps MCP tools. Use `--no-mcp` to skip MCP connections.

Place `--agent-dir DIR` before or after a subcommand to isolate settings, authentication, and packages. CLI options may follow the prompt. After `--` all arguments are positional. Repeat `--skill`, `--theme`, `--prompt-template` and `--append-system-prompt` to combine sources. System prompt arguments can be text or paths to files. `--no-themes`, `-ns` and `-np` turn off discovery while retaining explicit paths. Use `--verbose` for startup counts and `PI_OFFLINE=1` for cached packages.

In full-screen mode, labelled Markdown code fences use the active theme's syntax colors while the answer arrives. Identical code blocks reuse their colors from the previous frame. A theme change or new message clears that cache. Expanded `read` results use the file path to select a language and show the requested line range. A `write` preview shows the first ten lines as the model generates the call. The terminal tracks up to 16 interleaved writes and keeps the first 64 KiB of each JSON argument stream for live display. The tool uses the complete arguments after the model finishes. Use Ctrl+O to expand it unless you changed the shortcut. Go code uses the standard scanner. Other supported languages use [Chroma](https://github.com/alecthomas/chroma) grammars loaded on first use. Unlabelled or unknown languages and snippets above 64 KiB keep the plain code-block style. The grammar archive is reproducible with `go generate ./internal/ui/tui`.

Use `/help` for commands. `/model` (Ctrl+L) and `/thinking` open searchable selectors, `/model provider/id` selects a model. `/new`, `/resume [FILE]`, `/clone`, `/tree` and `/fork ENTRY_ID` manage sessions. `/export FILE.html` writes a self-contained HTML transcript.

## Model catalog

The default reasoning effort for a known reasoning model is `medium`, adjusted to a supported level. Models without reasoning default to `off`. Use `--thinking off` to turn it off where supported, or set `defaultThinkingLevel` in your profile. Reasoning can affect latency and token costs.

Set `"thinkingBudgets": {"low": 2048, "medium": 4096, "high": 8192}` in `settings.json` to override numeric reasoning limits. `minimal` is also supported. The extended levels share the high budget. Trusted projects can override individual levels. The Go SDK exposes `Client.ThinkingBudgets`. Adaptive Claude models and level-based Gemini models use effort levels.

Anthropic, Bedrock and OpenAI Completions use the model's output limit and the remaining context. For compatible Completions endpoints, opt in with model `compat.thinkingTokenBudgetField` set to `thinking_token_budget`, `thinking_budget` or `thinking_budget_tokens`. The budget shares the response limit and reserves 1,024 tokens for the answer where possible. Gemini models can select `compat.thinkingConfig` as `"budget"` or `"level"`.

The bundled [Pi catalog](https://pi.dev/api/models/revisions/sha256-06f4aa900bf508b51715f729198d49f942a0f4e07cfb4b628bf28c00d32b371b?types=chat,image,classifier) matches the upstream Nix pin. Search with `pi --list-models gemini` or `pi.SearchModels("chat", "gemini")`. The SDK can also search image and classifier metadata. RPC session cost estimates multiply reported usage by the snapshot's per-million token rates. These estimates omit provider-specific tier adjustments and unreported usage. Always check actual billing with the provider.

### Gateway and token plan presets

The model picker switches protocol and endpoint together for mixed catalogs such as OpenCode, Fireworks and OpenRouter. `--base-url` or `--api` pins the initial route. The Go client resolves all **1,695 chat entries across 43 providers and 11 protocols** in the pinned snapshot. The offline test builds each request, checks its endpoint suffix, returns a synthetic response for that protocol and verifies the decoded reply. It does not check live account access, remote model behavior or every optional parameter.

```sh
go test -count=1 -v ./internal/config -run TestBundledChatRoutes
go test -count=1 -v ./internal/integration/external/llm -run TestCatalogChatRoundTrips
```

| Chat protocol | Catalog entries |
|---|---:|
| OpenAI Chat Completions | 740 |
| Anthropic Messages | 444 |
| Amazon Bedrock ConverseStream | 211 |
| OpenAI Responses | 139 |
| Azure OpenAI Responses | 41 |
| Pi Messages | 36 |
| Google GenerateContent | 34 |
| Mistral Conversations | 22 |
| Google Vertex AI | 14 |
| OpenAI Codex Responses | 10 |
| Google Interactions | 4 |

| Provider | Environment variables |
|---|---|
| `opencode`, `opencode-go` | `OPENCODE_API_KEY` |
| `fireworks` | `FIREWORKS_API_KEY` |
| `vercel-ai-gateway` | `AI_GATEWAY_API_KEY` |
| `cloudflare-workers-ai` | `CLOUDFLARE_API_KEY` and `CLOUDFLARE_ACCOUNT_ID` |
| `cloudflare-ai-gateway` | Both Cloudflare values above and `CLOUDFLARE_GATEWAY_ID` |
| `qwen-token-plan`, `qwen-token-plan-individual` | `QWEN_TOKEN_PLAN_TEAM_API_KEY` or `QWEN_TOKEN_PLAN_INDIVIDUAL_API_KEY`, falling back to `QWEN_TOKEN_PLAN_API_KEY`. The `-cn` presets insert `_CN` before `_API_KEY`. |
| `xiaomi-token-plan-ams`, `xiaomi-token-plan-cn`, `xiaomi-token-plan-sgp` | `XIAOMI_TOKEN_PLAN_AMS_API_KEY`, `XIAOMI_TOKEN_PLAN_CN_API_KEY` or `XIAOMI_TOKEN_PLAN_SGP_API_KEY` |

### Classification

`client.Classify(ctx, input, pi.ClassifierOptions{})` accepts a `pi.ClassifierContext` with a state object, optional image blocks and named questions. Set `Criteria` to a map of choices or the meanings of "true" and "false". Use `Levels` for ordered scores. The result retains reported usage even when an answer is refused. Callers must supply a key or token resolver. Cloudflare also requires a base URL containing the account ID.

```go
input := pi.ClassifierContext{
    State: map[string]any{"testOutput": "ok example.org/demo"},
    Questions: map[string]pi.ClassifierQuestion{
        "passed": {Type: "bool", Instructions: "Did the test pass?",
            Criteria: map[string]string{"true": "passed", "false": "failed"}},
    },
}
result, err := client.Classify(ctx, input, pi.ClassifierOptions{})
if err != nil {
    return err
}
fmt.Println(*result.Answers["passed"].Probability)
```

### Image generation

Call `client.GenerateImages(ctx, []pi.Block{{Type: "text", Text: prompt}}, pi.ImagesOptions{AspectRatio: "1:1", Size: "1K"})` with a `pi.Client` configured with `HTTP`, `Provider`, `Model` and `Key` or `Token`. Use `pi.LookupModel("image", provider, id)` to inspect the endpoint and capabilities. For a custom model, provide `BaseURL` and `API`. Supported APIs are `openrouter-images`, `openrouter-chat-images` and `pi-image`. Output contains text and inline base64 image blocks. On failure check both the Go error and the returned result for reported usage. The client makes one request per call.

## Context management

You can keep typing during manual compaction. The first submitted message starts a turn when the summary is ready. Remaining messages keep their steering or follow-up behavior. Cancelling a turn or a failed compaction restores unsent text to the editor. The `app.message.dequeue` shortcut restores queued text without interrupting the model.

Agent turns continue until the model finishes or the caller cancels. Set `--max-turns N` to cap the number of turns per prompt. Use `/retry` to continue from a pending user message or completed tool result without repeating that tool.

Use `--session` with a file path, exact local ID or ID prefix. `--session-id build-42` opens that exact local session or creates it. `--fork build-42 --session-id experiment` copies the active branch into a new session in the destination directory. For sessions in another project, pass the source file path explicitly. The active branch restores its reasoning level and model within the current provider. Explicit startup model and thinking flags take precedence. Switching to another provider requires an explicit selection.

Start with `pi -r` or `pi --resume` to pick a conversation before sending a prompt. In the full-screen chat `/resume` searches the current session directory by name, ID, and user or assistant text. Combine words, use `"quoted phrases"` or `re:pattern` (Go regular expressions). Esc cancels the selection.

In full-screen mode use `/tree` to filter and select entries. Selecting a user message restores its text for editing and branches from its parent on the next submission. Selecting an assistant response continues from that response. After choosing a destination in the tree, leave the old branch as-is or summarize it with optional instructions. The default is no summary. A summary uses the current model and can incur charges. It includes the diverging messages after context edits and omits tool results. Esc cancels and preserves the current branch. Set `branchSummary.skipPrompt` to `true` to always move without summarizing. `branchSummary.reserveTokens` defaults to 16384. Direct `/tree ENTRY_ID` moves without a model call. `/fork` creates a separate session from a user message. Use `/label <entry-id> [text]` to set or clear a label.

Live compaction redraws retained messages between an earlier-history notice and the summary. Use `/tree` to access the original messages. The JSON and RPC streams now use `compaction_start` and `compaction_end` for both automatic and manual compaction. These replace the old `auto_compaction_*` event names. An end event includes `reason`, `aborted` and `willRetry`, with `result` on success. A pending RPC `compact` request accepts `get_state` and `abort`. Go callers can use `Chat.CompactWithEvents` and `Event.Wire()` for the JSON event shape.

Use `/compact` in the interactive prompt to summarize older turns. Automatic compaction is enabled by default before model requests, including between groups of tools. It follows the catalog context size, falling back to 128000 tokens. Use `--context-window 0` to disable it or set `compaction.enabled`, `compaction.reserveTokens` and `compaction.keepRecentTokens` in settings. Set `compaction.modelOverrides` by exact `provider/modelId` for independent reserve and recent-token limits. Each field inherits from the matching user override and then ordinary settings. Defaults are 16384 reserved and 20000 recent tokens. Use `modelThinkingLevels` for startup reasoning levels. Explicit command-line levels take priority. The threshold uses the last valid provider token count plus an estimate for newer messages. Without reliable counts it estimates from the projected history. After compaction, `/session`, `Chat.ContextUsage()` and RPC `get_session_stats` show pending context usage until a new reply reports usage. Compaction calls the configured model and can incur charges. It appends a summary and a reference to the retained turns. All previous entries remain in the session file.

## Responses and attachments

For `--provider amazon-bedrock` set `AWS_BEARER_TOKEN_BEDROCK` or configure the AWS SDK credential chain. `AWS_REGION` takes precedence over `AWS_DEFAULT_REGION`. An inference-profile ARN selects its embedded region. An explicit `--base-url` disables automatic AWS signing. In the Go SDK, set `Client.Bedrock.UseCredentialChain` for signed requests to standard AWS endpoints. The [ConverseStream](https://docs.aws.amazon.com/bedrock/latest/APIReference/API_runtime_ConverseStream.html) adapter reads binary AWS events, groups tool results and preserves reasoning signatures. Tests cover local fixtures and request signing with dummy credentials.

For `--provider google-vertex` set `GOOGLE_CLOUD_API_KEY` for express mode. Alternatively, configure `GOOGLE_CLOUD_PROJECT` (or `GCLOUD_PROJECT`), `GOOGLE_CLOUD_LOCATION` and an application default credentials file. The adapter checks the gcloud config directory or an absolute path in `GOOGLE_APPLICATION_CREDENTIALS`. It supports authorized-user and service-account JSON with the Google OAuth token endpoint. External-account federation and metadata-server credentials are unsupported. Custom endpoints do not automatically receive local Google credentials.

Use `--provider mistral` with `MISTRAL_API_KEY` for Mistral Conversations. The default model is `mistral-medium-latest`. The adapter handles typed thinking blocks, tool IDs, prompt cache usage and original finish reasons. Set `Client.Mistral.CacheRetention` to `"none"` in Go to disable the session cache key and affinity header.

For `--provider azure` set `AZURE_OPENAI_API_KEY` and either `AZURE_OPENAI_RESOURCE_NAME` or `AZURE_OPENAI_BASE_URL`. The base URL takes precedence. Set `AZURE_OPENAI_DEPLOYMENT_NAME_MAP` to comma-separated pairs such as `gpt-6.2-sol=production,deepseek-v4-pro=review` when deployments have different names. The model ID in a session stays unchanged. Responses uses `AZURE_OPENAI_API_VERSION` (default `v1`). The DeepSeek preset uses Chat Completions. In Go, `Client.Azure` accepts `AzureOptions` with `APIVersion` and `DeploymentName` overrides.

The HTTP adapters do not follow redirects with model requests. Configure the final endpoint directly.

Use `--provider radius` with `RADIUS_API_KEY` or `pi auth login radius` for the native `pi-messages` endpoint. Radius supports browser sign-in, a full redirect URL with `--manual-code` and device login with `--device-code`. Set `PI_RADIUS_GATEWAY` to a trusted HTTPS origin before signing in to another gateway. HTTP is allowed only on loopback. The gateway receives the environment key if one is set and no saved account takes precedence. Saved credentials are bound to their issuer. Old entries without an issuer work only with the default gateway. Sign in again after switching gateways. The CLI prints custom sign-in links for manual navigation.

For automatic selection, `pi --provider radius` checks the authenticated gateway's catalog first. A recommended `defaultModel` must be a chat model in that response. The recommendation is never restored from disk. A configured model, an explicit key, a custom endpoint or `--offline` skips this startup request. Run `pi --list-models radius` to refresh the catalog explicitly. The cached list replaces the public defaults for that gateway, including when it contains no chat models. Switching gateways hides the old list. A failed refresh preserves the last usable list. Model responses cannot redirect requests or supply authentication headers.

For another compatible service, set `--api pi-messages`, `--base-url`, `--model` and an explicit gateway key via `PI_API_KEY`. The Go client exposes `PiOptions` for temperature, max tokens, cache retention, session ID, tool choice and debug routing. The adapter requires an explicit terminal event and complete content blocks.

Chat Completions separates reasoning from the displayed reply. The client preserves OpenRouter reasoning details and GitHub Copilot opaque state for subsequent requests to the same provider, model and API. These values can be sensitive and are saved with the session. Use `--no-session` to keep them in memory. Reported OpenRouter totals take precedence over estimates when billing data is complete, including upstream charges for bring-your-own-key requests.

Use `--api openai-responses` for the Responses endpoint. The standard OpenAI preset uses Responses. Custom OpenAI URLs default to Chat Completions. Override this with `--api`. `--thinking medium` requests reasoning effort on models that support it. For supported Claude models the catalog selects adaptive thinking or a token budget. Signed and redacted blocks are stored with the session and replayed only to the same Anthropic model and provider. Use `@image.png` to attach an image with a prompt. JPEG, GIF and WebP are supported subject to the selected model. By default, the chat sends images to the configured endpoint and saves them in the session unless `--no-session` is set. Use `images.blockImages: true` in `settings.json` or **Block images for models** in `/settings` to replace image blocks with text in subsequent chat requests, including tool results and replayed history. This does not redact the journal, hide pictures on screen or prevent a shell command from reading the file. Set `images.autoResize: false` to keep the original dimensions for command-line, clipboard, RPC and read-tool inputs. Model-specific limits still apply.

```sh
pi --provider openai --api openai-responses --model gpt-5 --no-tools --no-session -p @diagram.png "Describe this diagram"
```

## Configuration and trust

User settings live in `~/.pi/agent/settings.json`. Set `PI_CODING_AGENT_DIR` or `--agent-dir` to isolate this installation. The supported settings include defaultProvider, defaultModel, defaultThinkingLevel, enabledModels, defaultTools, steeringMode, followUpMode, sessionDir, tuiMode, retry.enabled and defaultProjectTrust. Project settings override user settings and explicit flags take precedence.

Transient model failures use `retry.maxRetries` (3), `retry.baseDelayMs` (2000) and `retry.maxAgentDelayMs` (60000). Provider transport settings are `retry.provider.maxRetries` (0), `retry.provider.maxRetryDelayMs` (60000) and `retry.provider.timeoutMs` (optional total request deadline, disabled by default). A server-requested delay above the configured limit stops retries. RPC `abort_retry` cancels an active delay.

`httpIdleTimeoutMs` limits the wait for model HTTP headers and each blocking response read. Its default is 300000 ms. A response can keep streaming beyond five minutes while data arrives. Use `0` or `"disabled"` for a local model that pauses longer. An explicit total request deadline still applies. The `/settings` menu offers 30 seconds, 1, 2 or 5 minutes, and disabled. It also lets you change `transport` and `sessionShareDestination` for future actions. Changing the share destination does not upload anything.

**Startup can execute MCP commands.** User resources load automatically, including `mcp.json`, `prompts/`, `skills/`, `SYSTEM.md` and `APPEND_SYSTEM.md`. Project resources under `.pi/` require trust. Use `--approve` or `--no-approve` for one run. Before loading protected project resources, user-profile extensions and extensions explicitly named with `-e` can handle `project_trust`. A handler can return `{ trusted: "yes" }`, `{ trusted: "no" }` or `{ trusted: "undecided" }`. The first yes or no wins. Set `remember: true` to store it for this directory. Project-discovered extensions are loaded after this decision. The command-line trust flags bypass these handlers. With an interactive terminal, the startup context has `mode: "tui"` and provides `ctx.ui.select`, `confirm` and `input` using built-in styling and keys. Print, JSON and RPC modes expose `hasUI: false`. A confirmation returns false there and input or selection returns undefined. The startup context does not expose a session manager. Unanswered requests fall back to saved decisions and settings.

The closest matching directory in the agent directory's `trust.json` takes precedence over defaultProjectTrust. Without a saved decision the default is to ask in an interactive terminal and skip protected project resources in print, JSON or RPC mode. In an interactive session, `/trust` shows the nearest saved decision and paths. Use `/trust allow` or `/trust deny` for this folder, `/trust parent` to trust the parent and clear the current override, or `/trust clear` to inherit the parent decision. Changes take effect on the next launch. Trust does not sandbox tools.

When tools are enabled, visible skill names, descriptions and file paths are included in the system prompt. Set `disable-model-invocation: true` in the Markdown frontmatter to hide a skill from the model while keeping its explicit slash command. RPC `get_commands` reports descriptions and source paths.

Unless `--no-context-files` is set, the agent directory and ancestors from the filesystem root to the working directory contribute instructions even for untrusted projects. Each directory selects the first available AGENTS.override.md, AGENTS.md or CLAUDE.md (including uppercase MD variants). Use `--no-mcp` to disable MCP completely.

### Custom providers

Use `models.json` in the agent directory for additional chat endpoints. For example, the following configuration enables `pi --provider team --model coder`.

```json
{
  "providers": {
    "team": {
      "baseUrl": "https://example.com/v1",
      "api": "openai-completions",
      "apiKey": "$TEAM_API_KEY",
      "models": [{"id": "coder"}]
    }
  }
}
```

Use `modelOverrides` inside a provider to tune an existing chat model without replacing its whole catalog entry. For example, `"modelOverrides": {"coder": {"contextWindow": 65536, "maxTokens": 8192, "cost": {"input": 0}}}` updates two limits and keeps the remaining rates. Profile overrides apply after model registration, including extension and refreshed models. They can set the name, reasoning support, effort mapping, input types and limits, prices and supported compatibility flags. They cannot change the endpoint, model ID or API. A missing ID stays missing.

For custom endpoints, set `compat` on the provider for shared defaults. The model definition takes precedence, followed by its override. Request headers follow the same order. Only the selected model's headers are resolved. Header values are excluded from model listings.

An explicit API key takes precedence over an `api_key` entry in the agent directory's `auth.json`, then the provider's `apiKey` and finally its standard environment variable on its built-in URL. The client supports literal keys, environment interpolation and provider headers. Command-based secrets and OAuth entries are not executed. An explicit `--base-url` bypasses stored keys and provider headers.

## Telemetry

The optional `telemetry` package provides callback-scoped tracing, explicit carriers, links, counters and histograms. Use `recorder := new(telemetry.Memory)` with `telemetry.WithAdapter(ctx, recorder)` on model requests or `durable.Options{Telemetry: recorder}` on a harness. Retrieve detached snapshots with `recorder.Spans()` and `recorder.Measurements("")`. Use `recorder.FindTraces(telemetry.TraceQuery{Errors: true})` for failed traces, newest first. Continue with the returned cursor and the same filters. `recorder.GetTrace(id)` returns the complete recorded trace. `telemetry.RenderTrace(trace.Spans)` formats the call tree with events, links and durations. `recorder.FindMetrics` returns one row per measurement. Time bounds are inclusive Unix milliseconds. There is no network exporter or implicit global recorder. Model request spans record the effective API, stop reason, response ID, reported usage and cost when available. They count UTF-16 code units for completed blocks and tool argument fragments. Cancellation records `aborted` with an OK span status. Provider failures use `provider_error`. Built-in instrumentation excludes prompts, output text, argument contents and provider error bodies. Treat attributes supplied by your own code as potentially sensitive.

## Durable Go SDK

### Versioned tasks

Register `durable.TaskDefinition` values in `durable.Options.Tasks`. Each definition has a unique name, a positive version, an initial phase name and a map of phase handlers. Submit `durable.Input{Task: &durable.TaskInput{Kind: "review", Data: payload}}` to run one through the same scheduler as conversations. A task returns JSON in `Result.Output` and leaves chat history untouched.

Each handler receives the input and its most recently committed state. Return `TaskStep{Next: "review", State: data}` to save a transition, or `TaskStep{Output: result}` to finish. A phase may use `Suspend` and return `ErrSuspended`. Supply a `Migrate` function to upgrade older checkpoints and an `Abort` handler for cleanup under a fresh context. Reopen with the definitions needed by pending work. A crash can repeat the current handler, so use stable operation IDs for side effects. See [the restart and migration test](../sdk/durable/tasks_test.go).

### Recovering a tool call

Inside a tool, call `durable.SaveToolState(ctx, receipt)` with a JSON operation identifier. In `Options.RecoverTools` register a callback under the tool name that looks up the existing operation. After an interruption the callback receives the original call and its saved receipt. Make the lookup safe to repeat and avoid storing credentials in receipts. If an external service cannot deduplicate work, a crash between submitting an operation and saving its ID can still leave the outcome unknown. See [the two-store recovery test](../sdk/durable/tool_state_test.go).

### Live progress

Set `durable.Options.OnProgress` for model text deltas and `pi.ReportToolProgress` updates. The callback runs synchronously on the originating worker and can run concurrently in different conversations. Keep it short. A panic in the callback emits a `listener_error` report and the operation continues. Progress data is visible to the callback. These updates are transient and stay out of chat history and telemetry. A tool receipt is persisted separately in the checkpoint.

### Conversation scheduling

Import `github.com/gonnafaraway/pi-go/sdk/durable` and call `durable.Open(path, durable.Options{Model: model, Tools: tools})`. An empty path selects memory, a `.jsonl` suffix selects a synced append-only journal and other paths select SQLite. Use a separate file from CLI sessions and TypeScript Pi storage. The Go checkpoint format is independent. JSONL appends complete snapshots and can grow quickly.

Use `h.Root().Submit(durable.Input{Text: prompt, RequestID: id})` and `submission.Wait(ctx)`. Call `h.Resume()` on reopen, or wait on `h.Root().Submission(id)`. Closing interrupts work and leaves pending checkpoints on disk. A cancelled wait only detaches its caller. After an interruption the default is to record a tool error. `ReplaySafe` opts a tool into re-execution. A saved receipt plus a registered `RecoverTools` callback takes precedence over repetition. A repeated model attempt can incur another charge. Use concurrency-safe model and tool adapters when multiple conversations share one harness.

Use `parent.Spawn(durable.Input{Text: prompt, RequestID: id})` for an independent child with a fresh history. Within one parent, reusing an ID returns the same child and submission, even after restart. Each child runs concurrently and shares the configured model and tools. These tools may access the same files. Use separate working directories or read-only tools for work that could conflict.

`durable.WaitAny(ctx, a, b)` reports a settled submission and its index. `durable.WaitAll(ctx, a, b)` returns both results in input order. Cancelling either wait leaves the children running. Call `a.Conversation().Abort()` to interrupt a child. `h.TaskGraph()` and `h.WatchTaskGraph(ctx, revision)` expose the current queued and active submissions without prompts or answers. An independent read-only harness can follow commits made by a writer.

Use `durable.DefineSignal[T]` to define a named, versioned JSON reply. Call `signal.Deliver(sub, key, value)` to send it, even before a worker starts waiting. A model or tool can call `sub, ok := durable.CurrentSubmission(ctx)` and then `signal.Wait(ctx, sub, key, deadline)`. The first valid reply wins. The reply or expiry survives a restart. Cancelling a wait leaves the key open. Call `conversation.AbortAndWait(ctx)` to withdraw queued inputs in order and wait for active work to stop. Signal values are absent from views and task graphs but may remain in historical checkpoints on disk.

Inside a model or tool call, use `durable.Sleep(ctx, "choice", deadline, answer.Key("yes"), answer.Key("no"))`. A zero deadline waits indefinitely for a signal. A deadline alone creates a timer. When several signals are ready, the first listed key wins. Read its value with `answer.Wait(ctx, sub, wake.Key, time.Time{})`. Use a stable wait ID per step so replay returns the same choice. A second wait with a different ID cannot consume the winning key again. A timeout expires all missing keys. The task graph shows the pending keys and deadline without their values.

After a restart, call `Resume` to schedule all conversations. A sleeping model is re-entered once its wake is ready. A tool requires a saved receipt and recovery callback or an explicit `ReplaySafe` policy to resume. Code before the wait can execute again, so make earlier side effects idempotent. Use `Sleep` when the current call must keep its stack. For replayable work, `Suspend` releases the worker while waiting. Return its error immediately so the harness can store the pause and re-enter the step when it wakes.

```go
wake, err := durable.Suspend(ctx, "choice", deadline, answer.Key("yes"), answer.Key("no"))
if err != nil {
    return "", err
}
return wake.Reason, nil
```

An indefinite wait holds no worker or timer. A timed wait uses one timer. On wake-up the model or tool runs again from its beginning. Under the same ID the recorded wake wins over a newly computed deadline. A tool without an explicit replay policy gets `ErrReplayUnsafe`. Ordinary suspensions do not count against the crash restart limit.

To notify another pending submission in the same harness, set `Notify: receiver.Notify("build")` on the input. The sender's result and the signal are written together in one SQLite transaction or JSONL batch. The receiver can call `durable.SubmissionSettled().Wait(ctx, receiver, "build", deadline)` before or after that commit, including after a restart. The value carries the source conversation ID and the submission result. Completed and unanswered inputs notify. Withdrawn queued inputs do not. A missing, closed, expired or duplicate destination leaves the sender's result intact.

Set `Input.AbandonOnRestart` for work whose caller cannot resume. The first scheduling operation in a later harness ends the active turn as `unanswered` and withdraws flagged queued inputs with reason `restart`. This also ends the turn's foreground children. The original children of a sleeping tool that is safe to replay survive their own abandonment flag while their owner is resumable. Other queued inputs and independent or background tasks keep their own policies. Steering already merged into a turn shares its lifetime. Opening the store to inspect it does not trigger cancellation.

Use `sub.SpawnOwned(input, false)` during a model or tool call when the answer must wait for a child. Pass `true` for background work. A parent in `completing` resumes without repeating its model call. `conversation.AbortTree(ctx, true)` also cancels background descendants. Forks and children created with `conversation.Spawn` remain independent. SQLite stores each group in one transaction. JSONL uses one array line for a group, so older readers that only accept one object per line cannot open such journals.

## Authentication

Run `/login` or `/logout` in a full-screen session and choose a provider. You can also type `/login openai`, `/login openrouter --api-key` or `/logout openai`. Enter API keys only at the separate hidden terminal prompt. The selected account reloads without restarting the session. Logout removes only the stored entry. Environment variables, custom endpoints and keys supplied at launch still apply.

`pi auth login openai-codex` starts device authorization. The CLI refreshes stored credentials on demand. Alternatively, `PI_CODEX_ACCESS_TOKEN` accepts a current OAuth access token containing the account claim. For Codex Responses the CLI accepts `transport` in `settings.json`. Set `websocketConnectTimeoutMs` to change the 15-second handshake timeout. The value `"disabled"` removes the handshake deadline. The default `auto` and `websocket-cached` modes reuse a connection and send only the new input when the prior request, reply and settings still match. `websocket` sends the full input each time. `sse` always uses HTTP.

A rejected continuation retries once with full history. A WebSocket failure before the first response event can fall back to HTTP. After output begins, an interruption is reported without replaying that request. Connection reuse expires after five minutes idle or 45 minutes total. These paths are tested with local HTTP and WebSocket servers. Live Codex account behavior remains unverified.

`--provider google-ai-ultra` uses Google Interactions with a valid `GOOGLE_AI_ULTRA_ACCESS_TOKEN` or a non-expired OAuth entry in `auth.json`. To run `pi auth login google-ai-ultra`, configure `PI_GOOGLE_AI_ULTRA_CLIENT_ID` and `PI_GOOGLE_AI_ULTRA_CLIENT_SECRET` for a Google-approved desktop OAuth client registered for this application. The original Pi registration belongs to that project. Login uses a temporary loopback callback or the complete redirect URL with `--manual-code --no-browser`. Google may log and review prompts and responses under its [Unpaid Services terms](https://ai.google.dev/gemini-api/terms#unpaid-services).

The CLI stores the proof key with the tokens in `auth.json`. Keep this file private. It refreshes a bound token five minutes before expiry and handles a fresh nonce or server clock correction. Tests use synthetic credentials and verify the signed requests locally. Google approval and a live sign-in are still required for end-to-end verification. The Go default is `gemini-4-neon` because the upstream default `gemini-helium` is absent from the pinned snapshot.

Ten providers have interactive sign-in flows. In a build from this checkout, `pi auth login openai` requests ChatGPT subscription access to the OpenAI Responses API. It creates a stable `deviceId` in the global `settings.json` and sends this identifier during authorization. Browser sign-in listens on `127.0.0.1:1455`. To paste the complete final redirect URL instead, use `--manual-code --no-browser`. The issued client ID and scopes are stored with the grant. The direct subscription token is restricted to the built-in Responses endpoint. Use `pi auth login openai --api-key` for an API key. These exchanges were tested on a local fixture. Availability depends on your account and the provider.

`pi auth login anthropic` and `pi auth login openrouter` print a sign-in URL and wait up to five minutes for a loopback callback. Anthropic uses port 53692 when available and requests profile and inference access. For a terminal on another machine, append `--manual-code --no-browser` and paste the sign-in code or redirect URL into the hidden prompt. The CLI checks the redirect address and state before exchanging a callback URL. Kimi, GitHub Copilot, OpenAI Codex, xAI and Meta use device codes. Run `pi auth login xai` or `pi auth login meta` for the subscription flows. xAI renews access five minutes before expiry. Meta uses a separate identity token to obtain a 24-hour inference key. The model endpoint receives only that inference key. Provider approval and subscription eligibility still apply. The test suite simulates all network exchanges for both providers. `pi auth login kimi-coding` displays a device code. In a terminal the CLI also tries to open the provider sign-in page. Use `--no-browser` for manual navigation. Use `pi auth login <provider> --api-key` for a hidden terminal prompt. Credentials are stored in the agent directory's `auth.json`. For GitHub Copilot individual accounts, set `COPILOT_GITHUB_TOKEN` to a Copilot API token or configure your own device-flow OAuth application with `PI_GITHUB_CLIENT_ID` and run `pi auth login github-copilot`. Access depends on provider approval for the client. The exchange is tested against a simulated service only. Enterprise account discovery and model policy changes are unsupported. Kimi and Copilot tokens refresh on demand. OAuth tokens are restricted to the built-in provider endpoint.

Run `pi auth check --provider openrouter --json` for a non-secret status. Exit codes 0, 1 and 2 mean ready, not ready and invalid respectively. `pi auth logout openrouter` removes the stored entry only. `--credentials`, `print-api-key` and `print-bearer-token` explicitly print secrets. Do not pipe them to logs. `auth check --credentials` emits the value alone, or adds the `credentials` field with `--json`. Use `--no-refresh` for a read-only check. It can return an expired stored token. An AWS profile or Google Application Default Credentials can be configured without a printable secret. In that case `--credentials` reports `credential_not_available`. The default minimum remaining lifetime for `print-bearer-token` is 30 minutes. Override it with `--min-expiry 5m`.

## Packages

`pi update --models` forces a fresh check of configured public catalogs even inside the four-hour cache window. `pi update --extension <source>` targets one package. `pi update --extensions` updates the profile's packages. Add `--local` to update only the current project's packages.

**Release archives.** Run `pi update --release` for a standalone `pi` or `pi.exe`. It uses the GitHub CLI (`gh`) with access to `gonnafaraway/pi-go`. The updater fetches the latest stable archive for your platform and `SHA256SUMS` from the same GitHub release, checks the digest and Go build metadata, and replaces only the CLI. This verifies download integrity and depends on trusting the release publisher. Windows retains one `pi.exe.previous` rollback copy. Reinstalling the same version or replacing a development build requires `--force`. An older stable version is refused. The original v0.1.0 binary predates this command.

Since v0.4.0 one executable contains every mode. Run `pi update --release` from v0.3.0 without `--with-tools`. The updater leaves old standalone tools alone. On v0.4.0 the old flag is accepted for scripts. Check the version and switch scripts to `pi env`, `pi evals` and `pi --desktop`. On Windows the installer keeps a `.previous` copy and records the old and new SHA-256 digests in a redundant journal. Unix installs use an atomic rename. The operating system releases the installation lock on process exit.

After an interrupted update, run `pi update --release` again. Recovery runs offline before a version check. It keeps a fully installed set or rolls back a partial set. The updater stops if a required backup or installed file has changed unexpectedly. Keep both journal files (`.pi-release.pending` and `.pi-release.pending.copy`) and all backups until recovery succeeds. Either journal can be missing or truncated. If the records disagree beyond a truncated prefix, the updater stops before moving any program. If Windows lost the CLI name between renames, the recovery-capable `pi.exe.previous` can run `update --release` directly via a process launcher. Do not start an unverified backup. Older builds without a journal require manual repair. A disk failure or loss of the journal itself can still require a reinstall.

`pi update`, `pi update self` and `pi update --self` update the CLI. For a Go-managed executable in `GOBIN` or the first `GOPATH/bin` directory, pi-go resolves the latest module through the Go toolchain and runs `go install` with that version. `--force` reinstalls a matching version. `--all` runs the CLI update followed by profile package updates. Executables in other directories require an explicit updater. Set `selfUpdateCommand` in the user profile to an argument array such as `["go","install","{installSpec}"]`. The whitespace-separated `PI_SELF_UPDATE_COMMAND` environment variable takes priority. The placeholders `{packageName}`, `{version}` and `{installSpec}` expand to the Go command path, module version and versioned install target. The updater runs from the user's home directory without a shell. Only configure trusted commands.

A fresh fullscreen chat shows new extension release notes from `CHANGELOG.md` or `pi.changelogPath` in the package manifest. Set that path to an empty string to disable notes for the package. Pi-go reads regular files of up to 1 MiB inside the package and records the first installed version silently in `extensionChangelogVersions` in your profile. The source and scope form the key. Toggle `collapseChangelog` in `/settings` for one line per update. Resuming a chat does not mark notes as read.

Use `pi install ./my-package`, `pi install npm:@scope/name@1.2.3` or `pi install git:github.com/owner/repo@v1`. Run `pi list`, `pi update --extensions`, `pi update <source>` and `pi remove <source>`. Use `--local` for project declarations. `pi remove` and `pi uninstall` unregister a local directory without deleting its files. For npm and Git they remove the configured package's current managed installation and its marked releases from the selected cache. Save changes outside managed checkouts before uninstalling. Older inactive directories without a release marker remain on disk. Use `-e <source>` for one run and `--offline` to prevent package downloads. Use `--agent-dir <path>` after the package subcommand for a separate installation.

Startup resolves packages from the user settings and trusted projects. An uncached remote package can start npm or git. Review source and dependency metadata before trusting it. Package installs use npm with lifecycle scripts disabled and Git over HTTPS. The managed cache is specific to pi-go. Local packages are never installed or modified. The loader recognizes conventional resource directories and the `pi` manifest's extensions, skills, prompts and themes. Settings may narrow these with filter arrays.

## Extensions

From a source checkout or an archive built after v0.1.0, try the [notes extension](../examples/extensions/notes.ts) without a provider key. The commands below use the same local session.

```sh
pi --offline --provider ollama --session ./demo.jsonl -e ./examples/extensions/notes.ts -p "/note Run the tests"
pi --offline --provider ollama --session ./demo.jsonl -e ./examples/extensions/notes.ts -p "/note"
```

The second command prints `Run the tests`. Notes stay on the selected branch. They are stored as custom entries and can appear in exports. Both calls run without inference.

The default system prompt points to the installed README, docs and examples. Set `PI_PACKAGE_DIR` to the extracted package root to keep local help available after moving the executable. If these files are missing, the prompt links to the repository. A custom system prompt omits these hints.

Pass `-e path/to/extension.ts` or `--extension path/to/extension.js` once per module. The Go-hosted runtime supports a subset of Pi's TypeScript extension API. Tests run the upstream `hello.ts`, `protected-paths.ts` and `input-transform.ts` examples unchanged. Pi discovers files in the agent directory's `extensions/` and trusted `.pi/extensions/`. Subdirectories may use `index.ts`, `index.js` or a `package.json` with `pi.extensions`. The `extensions` setting accepts paths and exclusions. `--no-extensions` suppresses automatic extension loading and the MCP, codemode and tool-search built-ins. Explicit `-e` arguments still load, including `-e builtin:mcp`. Review these modules before startup. In an idle terminal session, `/reload` rebuilds extension modules, MCP connections, templates and skills under the original trust decision. A failure during preparation leaves the previous resources active.

Trusted extensions can register MCP servers for the current session. A stdio server runs a local command with your permissions. An HTTP server can receive tool arguments. Use `--no-mcp` or `--no-tools` to prevent connections.

```ts
export default function (pi) {
  pi.registerMcpServer("docs", { url: "https://example.org/mcp", exposure: "deferred" })
  pi.on("mcp_servers_change", ({ servers }) => {
    // Each entry includes name, config and extensionPath.
  })
}
```

`pi.getMcpServers()` returns copies of extension registrations in order. Other loaded extensions can read these entries, so keep secrets out of the config. Only the owner can replace or unregister its entry with `pi.unregisterMcpServer(name)`. Names that differ only by a hyphen or underscore share one tool namespace. An entry in `mcp.json` takes precedence, including a disabled entry. Menu changes to temporary servers stay in memory.

Read initial registrations during `session_start`. Subsequent changes trigger `mcp_servers_change` after the current JavaScript callback returns. The bridge delivers up to 64 consecutive notifications per callback chain. Pi Go updates connections at startup, at message and turn boundaries, and between sequential tool calls. A running stream or parallel batch keeps its transport until completion. Each subsequent tool call checks the latest definition before execution. It does not forward model-provider credentials to extension servers.

After `session_start`, a `resources_discover` handler can return `promptPaths`, `skillPaths` and `themePaths`. The event reason is `startup` or `reload`. Relative paths start at the working directory. To ship files beside the entry module, use `join(import.meta.dirname, "file.md")` from `node:path`. The bridge also supports `dirname`, `fileURLToPath` from `node:url` and the entry module's `import.meta.url` and `import.meta.filename`. Bundled dependencies share the entry location. The theme picker uses the JSON `name`. The prompt and skill appear in command completion and RPC. Disabling a resource type also suppresses its discovered paths.

At startup or on `/reload`, `pi.registerProvider(id, config)` or `pi.registerProvider({id, ...config})` adds chat models to an existing provider or declares a provider using a supported API. `pi.unregisterProvider(id)` removes a registration from that module before initialization finishes. A synchronous `getDefaultModelId()` may recommend an available model. An explicit choice takes priority. To inspect an explicit provider without a model call, run `pi --offline -e ./provider.ts --list-models`.

Only load trusted provider extensions. Provider keys and headers can reference environment variables, which are expanded for requests to the configured endpoint. Changes to an existing account's endpoint require an explicit `models.json` entry. Use `getModels()` or an async `refreshModels(context)` to supply a catalog. The returned list replaces static extension entries. The extension sees `context.baseUrl`, `context.signal` and `context.allowNetwork`. In online refreshes, `fetch` supports same-origin GET requests up to 8 MiB and JSON or text responses. Only explicitly supplied headers are sent. In offline mode, return a local list. An invalid refresh leaves the previous runtime in place on `/reload`. Changes to live credentials and endpoints still require a restart. Custom streaming and extension OAuth are pending.

Dynamic providers can restore `context.stored?.models` offline. Use `await context.publish({ persist: { models, checkedAt: Date.now() }, update: () => { current = models } })` to save a snapshot and then update the models exposed by `getModels()`. The provider entry in `models-store.json` is shared with the original Pi. A concurrent change to that entry returns `false` and skips the update. Passing `persist: null` deletes the entry. Omitting `persist` leaves the file alone. Keep credentials and private header values out of the publication. The Go built-in catalog uses a separate `models-store.pi-go.json` file.

Extensions can persist private state with `pi.appendEntry`, bookmark entries with `pi.setLabel`, rename a session and read it through `ctx.sessionManager`. The bridge implements 13 read methods, including `getBranch`, `getEntries`, `getTree` and `getLeafId`. A two-run integration test restores a counter and two bookmarks while keeping the model history empty. Extension entries are stored in session files and can appear in exports. Avoid storing secrets.

Supported operations include `registerCommand` with argument text and `ctx.ui.notify`, RPC command discovery, session startup and shutdown, agent, turn, message and tool event observers, `registerTool`, `defineTool`, basic Type schemas, `input` transformations, `tool_call` blocking, `tool_result` content transforms and immediate promises. Hooks run serially. esbuild bundles relative imports and installed JavaScript dependencies. During full-screen and RPC prompts, startup and session transitions, extensions can use `ctx.ui.select`, `confirm`, `input`, `editor`, `notify`, `setStatus`, `setWidget` with text lines, `setTitle` and `setEditorText`. The terminal keeps dialog input separate from the prompt draft. RPC clients receive `extension_ui_request` events and answer dialogs with `extension_ui_response` using the request ID and `value`, `confirmed` or `cancelled`. In the terminal, dialogs during branch changes keep the current editor draft until the switch is accepted. During `/reload`, the outgoing `session_shutdown` and incoming `session_start` and `resources_discover` handlers can use the same UI. A configuration or compile error leaves the previous commands available. For RPC, start listening for these requests as soon as the process starts. A `session_start` hook may ask a question before the first command. Answer it immediately, even if a command is waiting for its response. During a session transition, ordinary commands wait in order. A timeout, abort or closed input dismisses the active dialog. Dialogs release the JavaScript execution timer while waiting for the user. Aborting a prompt or closing stdin ends outstanding dialogs. The bridge implements the path and URL helpers listed above. Other Node built-ins and the asynchronous I/O event loop are unavailable. Load trusted modules only. Hooks can see prompts and tool data, and are not an operating-system security boundary. RPC user Bash execution is separate from model tool hooks.

### Model registry in extensions

`ctx.model` exposes the active selection. `ctx.modelRegistry` provides `find`, `getAll`, `getAvailable` and `hasConfiguredAuth`. Use `findOfType` or `getModelOfType` to resolve a classifier or image model, and `getModelsOfType` or `getAvailableOfType` to list entries by type and optional provider.

The promise-returning `classify(model, context, options)` and `generateImages(model, context, options)` methods return a structured `stopReason` on failure. The Go host resolves the endpoint and credentials from the configured provider and ignores transport overrides in the extension's request. These calls may incur provider charges. Disable untrusted extensions. The upstream `jev-router.ts` example uses `TYPESAFE_API_KEY` for classification and a separate OpenAI Codex account for chat.

### Virtual models

A trusted TypeScript extension can register one selectable model that chooses a physical model for each request. For example, with two configured models under the provider `local`, save the following as `router.ts` and run `pi -e ./router.ts --model route/auto`.

```ts
export default function (pi) {
  pi.registerVirtualModel({
    provider: "route", id: "auto", name: "Automatic",
    async route(request, ctx) {
      const id = request.reason === "continuation" ? "deep" : "fast";
      const model = ctx.modelRegistry.find("local", id);
      if (!model) throw new Error("Missing model " + id);
      return { model, thinkingLevel: "off", state: { last: id } };
    },
  });
}
```

Use `request.previous` for the latest successful model. An automatic retry supplies `request.failed` when a physical request failed. `request.state` follows the current session branch. Returning the same state object or omitting it leaves the journal unchanged. Direct summaries run without reading or writing router state. `pi.unregisterVirtualModel(provider, id)` removes the overlay.

The host resolves the returned provider and ID against the active catalog. Only that provider's configured credentials and endpoint apply. Unknown and nested virtual targets fail before any provider request. Route callbacks run in the same embedded JS runtime as other extension hooks, with the same limits on asynchronous I/O.

## Execution environment

Use `pi env serve --token TOKEN` for the protocol v1 stdio service. The original client can invoke `pi serve --token TOKEN` directly. Only launch the service on an authenticated channel to a trusted host. The `exec` operation supports `window` and `spill`. Large remote shell results include a path on the execution host to the complete output. Treat the files as potentially sensitive and remove them when finished. The `env` package also provides a multiplexed connection over a caller-supplied duplex stream. Use only a trusted, authenticated transport. The sync token identifies the start of framing and provides no authentication. Use `env.OpenSearch` for a background file index with deferred directories and scoped fuzzy queries. Close the search when done. Use `Connection.ListFiles` for bounded directory traversal with Git ignore rules and per-request cancellation. File operations run with the process user's permissions and require absolute paths. The `exec` operation runs commands with the privileges of the service account and streams stdout and stderr. It supports argv, a shell command, working directory, environment, timeout and cancellation. The service only reads from stdin and writes to stdout.

For SSH, pin the verified host key under the selected alias in a dedicated known-hosts file. Use `target.AcceptHostKey(ctx, line)` with a verified OpenSSH line containing the alias, algorithm and public key. If a key of that type changes, the whole update fails with `env.ErrHostKeyChanged`. Confirm a rotation independently before calling `target.ForgetHostKey(ctx)` and adding the new keys. Use a separate plain file for these pins. The SDK leaves wildcard, hashed and multi-host records untouched.

Set `Daemon` to an existing remote executable or use `DeployDir` to install a trusted local build automatically. The SDK runs OpenSSH with strict key checking, batch mode and forwarding disabled. The executable and SSH config must be trusted. Set `LoginShell: true` for a POSIX host to start the daemon via `$SHELL -lc` and inherit the login profile. Keep the profile silent on stdout so it does not corrupt protocol frames. Automatic deployment ignores this option on Windows. The OpenSSH integration test uses a loopback server and temporary keys to verify host rejection, reconnect and file transfers.

```go
remote, err := env.NewSSH(ctx, env.SSHTarget{
    Host: "build-box", User: "developer",
    HostKeyAlias: "workstation", KnownHostsFile: knownHosts,
    Daemon: "/usr/local/bin/pi",
})
if err != nil {
    return err
}
defer remote.Close()
tools, err := remote.Tools(ctx, "/home/developer/project", "read", "edit")
```

For automatic installation, replace the `Daemon` field with `DeployDir: absoluteLocalDirectory`. Copy the matching release binary into the original package layout under that directory, for example `pi-env-linux-x64/pi-env`, `pi-env-darwin-arm64/pi-env` or `pi-env-windows-x64/pi-env.exe`. Only include builds you trust and want to share with that host. The SSH client detects the remote platform, compares SHA-256 digests on each connection and uploads the matching binary to Pi's per-user tools folder when needed. A failed transfer preserves the old binary. Older versions remain on disk.

Pass `tools` to the agent after checking `err`. Concurrent operations share the connection. When it drops, the interrupted tool returns an error. The next tool can reconnect. No shell command or partial edit is automatically replayed. For direct protocol calls, use `remote.Connect(ctx)` and reopen file handles after reconnecting.

Use `remote.Watch` to follow files across SSH reconnects, or `conn.Watch` for a single daemon connection. Pass absolute paths on the daemon host. Opening returns after the initial scan.

```go
watcher, err := remote.Watch(ctx, []env.WatchTarget{{
    Path: "/home/developer/project", Recursive: true,
    Exclude: env.WatchExclude{Hidden: true, Names: []string{"node_modules"}},
}}, env.WatchOptions{})
if err != nil {
    return err
}
defer watcher.Stop()
for change := range watcher.Changes() {
    // "paths" lists changed files or subtrees. "overflow" requires a rescan.
    if change.Kind == "failed" {
        return change.Err
    }
    // Refresh the affected files here.
}
```

The default directory budget is 10,000. Windows and known network or FUSE file systems on Linux default to polling every two seconds. Edits undone between snapshots can be missed. Other hosts prefer native notifications with snapshot reconciliation. Connection loss, native fallback or a slow consumer can produce `overflow`. Local tests use the original TypeScript watcher against the Go daemon and the Go client against a loopback OpenSSH connection. See [the reproduction steps](port.md#file-watcher-compatibility).

### Process pipes

Use `conn.OpenProcess(ctx, env.ProcessOptions{CWD: dir, Argv: argv, OnStdout: onData, OnStderr: onLog})` on a trusted daemon or `*env.Remote`. Supply an absolute working directory and an argument list. The executable runs directly. Use `Env` for overrides and `InheritEnv` to control inheritance. Each callback receives raw bytes in stream order and should return promptly.

Call `p.WriteInput(ctx, data)` to queue bytes, then `p.CloseStdin(ctx)` to send EOF after the queue drains. Use `p.Wait(ctx)` for the exit code after output delivery. Cancelling just the wait leaves the program running. Calling `p.Close()`, cancelling the opening context or losing the connection ends the process group. A reconnect never repeats an earlier command or replays stdin. Windows requires a working job object for this implementation.

### Interactive terminals

The fullscreen terminal saves four additional preferences through `/settings`.

| Setting | Default | Behavior |
| --- | --- | --- |
| `fullscreenScrollbar` | `auto` | Scrolling reveals the bar for one second. Drag the thumb or click the track. `always` reserves one column and `hidden` removes the bar. |
| `fullscreenCopyOnSelect` | `true` | Drag across transcript text to copy on release. When disabled, select and press Ctrl+C to copy. Clipboard access uses the same local or OSC 52 path as `/copy`. |
| `fullscreenExitOutput` | `transcript` | The normal terminal receives the visible conversation text on exit. Choose `resume-hint` to print only the command for reopening a saved session. Drafts and dialogs are omitted. |
| `terminal.showTerminalProgress` | `false` | Requests an indeterminate progress bar during work on terminals that support it. |

After a live compaction the notice above retained messages shows the pre-compaction token count. The summary follows those messages. Open `/tree` to see the full history.s

Use `conn.OpenTerminal(ctx, env.TerminalOptions{CWD: dir, Cols: 100, Rows: 30, OnData: onData})` on a trusted daemon. The same method works on `*env.Remote` over SSH. Omit `Argv` for the user's shell or specify a program and arguments. The callback receives raw terminal bytes and their offset. Return promptly so other requests can progress. Treat terminal control sequences as untrusted output.

Call `term.WriteInput(ctx, data)`, `term.Resize(ctx, cols, rows)` or `term.Foreground(ctx)` to control it. `term.Wait(ctx)` returns the exit code after output delivery. Cancelling just the wait leaves the program running. For an ordinary terminal, `term.Close()`, cancelling the opening context or losing the connection ends the program. The client never replays input after reconnecting. This implementation uses a Unix PTY or Windows ConPTY. Windows reports an unknown foreground job. The standalone `pi-env` daemon built from this checkout also advertises `keptPty` on Windows, Linux and macOS. The embedded `env.Serve` service only opens ordinary terminals.

Pass `Keep: &env.TerminalKeep{Scope: "my-project"}` in the options to keep a program alive. Save `term.Kept` and the next byte offset after the last chunk you processed. Call `term.Detach()` to leave the terminal running. After reconnecting, use `conn.ListTerminals(ctx, "my-project")` to discover running and ended programs. Resume with `conn.AttachTerminal(ctx, env.AttachTerminalOptions{Scope: "my-project", ID: id, From: next, OnData: onData})`. Multiple clients can attach at once.

Each program keeps its most recent 4 MiB of output in memory. `term.Attached.Skipped` reports missing bytes on reconnect. Watch for gaps between successive offsets if your reader falls behind. The scope groups terminals for one operating system user. Other programs running as that user can access them. A system service restart or a restrictive Windows job may end the holder with its parent. Close the program and discard its output with `conn.CloseTerminal(ctx, scope, id)` or `term.Close()`. Finished programs expire after 24 hours. Every five seconds the holder checks its private runtime directory. If temporary files disappear, it restores the directory, metadata and Unix socket while preserving existing readers. A new connection can fail until the next successful check.

### Local environment service

Use `env.Start(ctx, executable)` to launch a trusted local daemon or `env.Connect` for an existing duplex stream. Call `conn.Tools(cwd, "read", "edit", "write", "bash")` and pass the result to `pi.New` or `durable.Options.Tools`. Select `powershell` on Windows. Close the connection when finished. The working directory does not restrict filesystem access. Reads and edits are limited to 32 MiB, and remote writes are not atomic.

## Chord document and table synchronization

`sdk/chord/replica` reads format 1 snapshots and version 2 log batches from Pi. Use a zero-value `replica.Replica`, then call `Restore(ctx, snapshot)` and `Apply(ctx, batch, endSequence)`. `Get(id)` returns a detached live document. An invalid version, stale edit, truncated stream or checksum failure leaves the prior state unchanged. Replaying a received batch skips previously applied commits.

The in-memory replica supports document creation, base replacement, deltas and retirement. `Schema("owner:table")` returns column definitions, primary keys and indexes. `Row("owner:table", key...)` looks up a detached row in primary key order. Use `Page(ctx, "owner:table", replica.PageOptions{OrderBy: []string{"score"}, Limit: 25})` for a page of rows. Pass `page.Next` as `After` until the cursor is empty. The cursor includes the table, direction, sort columns and remaining key columns, so equal scores stay in a stable order. Each call reads the latest snapshot. The in-memory implementation scans the table and keeps at most one page of candidates.

Use `Where` with a JSON condition such as `{"gte":["score",10]}` for a filter and pass the same bytes to `Count(ctx, "owner:table", where)` to count matches without sorting. Filters use the recorded write vocabulary. Joins and correlated subqueries are unavailable.

Mixed batches can include table definitions, indexes, column edits, upserts, keyed mutations and filtered updates or deletes. If any affected-row count disagrees, the whole batch is discarded. The tests use four gzip fixtures generated with the original TypeScript codecs. SQLite coercion and all migration sequences have yet to be verified. The streaming codecs also expose the raw JSON records for other consumers. The decoder limits each decompressed line to 64 MiB. The replica is separate from the durable agent database.

`replica.OpenDirectory` opens a folder that already exists, including a mounted share. An unavailable mount fails to open. Use one writing process with one `Directory` instance per folder. Independent sessions can write concurrently. Each write streams to a private temporary file, syncs it and renames it. On Unix the containing directory is also synced. The slot is published after its batch. Readers follow the slot chain beyond a stale `head.json`.

```go
func restore(ctx context.Context, path, sessionID string) (*replica.Replica, error) {
    remote, err := replica.OpenDirectory(path)
    if err != nil {
        return nil, err
    }
    defer remote.Close()
    var copy replica.Replica
    if err := copy.Pull(ctx, remote, sessionID); err != nil {
        return nil, err
    }
    return &copy, nil
}
```

Call `Pull` on the same replica to resume. A missing or folded batch or an intervening archive can require a fresh restore. Check `errors.Is(err, replica.ErrHistoryUnavailable)`. A concurrent local import returns `replica.ErrConflict`. In both cases the pull leaves the current projection intact. Implement `replica.Source` to read from another backend.

Use `PutBatch` with an encoded body and `BatchInfo{After: start, To: end, Device: device}`. Set `Archive` for a full state. The result is `created`, `exists` with the original device and end, or `not_head` with the current sequence. An occupied slot is never overwritten. Check ownership before resuming an upload. `Sessions` and `GetMeta` expose session summaries and metadata. To compact a backup, publish and verify a covering snapshot with `PutSnapshot` before calling `FoldBatches`. Folding removes the selected bodies and retains their slots. `DeleteSnapshots` removes obsolete snapshots.

For incremental uploads, open a second directory for **local** bookmarks. Give each independent copy its own device ID. Reuse that ID on retries. Serialize uploads for each session.

```go
u := replica.Uploader{Device: deviceID, Remote: shared, Local: bookmarks}
result, err := u.Upload(ctx, sessionID, outbox)
```

Implement `Outbox` over the local store. Return ordered commits with Pi's original JSON writes. The uploader reads in pages, splits batches at 8 Mi UTF-16 code units and keeps oversized commits intact. If earlier commits are gone, implement `SnapshotExporter` to stream a gzip snapshot at the indicated head. The receiver can decline the body without reading it.

An acknowledged slot advances the bookmark before `Trim` runs. A retry recognizes an existing slot from this device. On `diverged`, keep the local changes and back up the copy under a different ID. On `behind`, pull the missing history before accepting edits. For `remote_empty`, decide whether to restart the backup before calling `DeleteState`. On `refused`, correct the reported problem before retrying. This API never merges competing edits automatically.

Use `NewFlushScheduler` with a `Flush` callback that calls `Upload`. Return errors for transient failures and handle permanent outcomes in the callback. Call `Notify(false)` after each commit or `Notify(true)` for an urgent save. The default delays are 5 seconds and 200 ms. Failed attempts retry after 1, 2, 4 and then up to 60 seconds, even if edits keep arriving. A commit during an upload retains its original deadline. Before releasing the store, call `Close` from outside the callbacks. It waits for the current upload and attempts a final flush.

### Scheduled backups with conflict copies

For Pi Roam's backup policy, use `StartBackup` instead of scheduling calls to `Upload` yourself. Pass the session ID, device, outbox, remote and a per-target local bookmark directory in `BackupOptions`. The optional `Report` callback receives transitions and the acknowledged head. Call `Committed(urgent)` after each transaction, `UploadNow(ctx)` for a manual save, `Close` to finish or `Stop` to leave pending edits in the outbox. Keep the parent context alive until shutdown.

An empty target causes one restart from the beginning. When another device has continued the original session, the backup writes copy metadata, records `<session>.copy` locally and uploads to `<session>.<eight hex digits>`. The next process resumes that copy. Supply a snapshot exporter if local history has been trimmed. A second conflict, a local history gap or a permanent refusal stops the backup and keeps the remaining edits. Resolve the cause before starting another backup.

### Radius backup transport

Use `sdk/chord/radius.Remote` in place of the shared directory for `Pull` and `Uploader.Remote`. Supply an `Access` callback that returns a trusted gateway, server ID and bearer for each request. Set `Uploader.Device` to that server ID. Radius records the server identity on the slot. Keep the bookmark folder local and separate for each target. This SDK does not read CLI credentials or start backups on its own.

The adapter requires HTTPS outside loopback and rejects redirects. Provide a context deadline for each operation. `Sessions(ctx, "")` starts a listing. Keep the returned cursor and pass it to the next call for updates. `GetMeta` and `PutMeta` read and replace a session description. `DeleteSession` removes that remote session. Missing bodies and metadata return `fs.ErrNotExist`. JSON replies have a 16 MiB limit. Batch and snapshot bodies stream separately.

## SQLite store compatibility

Use `sqlite.ApplyStoreSchema(ctx, db)` from `github.com/gonnafaraway/pi-go/sdk/chord/sqlite` with a trusted UTF-8 SQLite database. It creates or upgrades the Chord metadata, document, revision and outbox tables. The current schema can reopen read-only. Back up older databases before upgrading. Schema 4 prevents older Pi readers from applying the definition reset twice. The function covers Chord storage tables. Application-specific document and plugin migrations remain separate.

## Pi Roam desktop client

On Windows with WebView2, start `pi --desktop` from the directory you want to work in. Use a named profile to keep projects and conversations separate. You can also build from source.

```powershell
go build -o bin/pi.exe ./cmd/pi
.\bin\pi.exe --desktop --pi dev
```

Run `pi --desktop` for the default profile or use `--dir <path>` for a trusted data directory. If the selected channel is absent, the same process starts a private HTTP server on an ephemeral IPv4 loopback port. Closing the window cancels active work and stops that server. A busy channel or a failed identity check never triggers this fallback.

### Built-in workspace

The local chat uses the existing Pi provider configuration. Sign in with `pi auth login <provider>` or configure an endpoint first. Leave the model field empty for your default, select a suggestion from the local profile or enter `provider/model`. Suggestions contain only model identifiers. The list is loaded without a network refresh. Press Enter to send, Shift + Enter for a newline, or Stop to cancel. **New chat** starts a fresh journal. The chat menu lists conversations for this profile and working directory by name or first prompt. Selecting a chat or starting a new one switches tools off. The most recently updated journal reopens automatically. Journals live in `%APPDATA%\pi-go\desktop` under profile and working-directory identifiers. Only one window can write to a journal at a time.

The embedded UI and the agent run inside `pi.exe`. The window redeems a one-time owner token. Chat endpoints require a bearer token. No project extensions, MCP servers, skills or context files load automatically in this mode. File and command tools require confirmation in the window. Enabling them gives the model the same operating-system access as the current user. The model may run remotely even though the window and HTTP server are local. The embedded workspace implements chat and session history. Roam plugins and remote synchronization still require a full Pi Roam host.

### Existing Roam server

When a server answers, the window verifies the named pipe against the server key, checks the saved sign-in at `/_pi-roam/signed-in` and asks for an owner link only when the sign-in is missing or rejected with HTTP 401. WebView2 keeps the login in local storage for the selected profile. The Windows host resolves junctions and short names, then uses Pi's `pi-roam:` profile key with the uppercased directory. For the older server use `pi --desktop --legacy-p4`. This explicitly selects the original pipe, `/_p4/signed-in` and the separate `p4:` profile. Signing in to a new profile leaves the old one intact. The SDK equivalent is `Protocol: roam.LegacyP4` on `roam.Client` or `roam.Server`. Identity failures never select a different protocol. During sign-in only the check document may load. After sign-in the document filter permits the selected server and blocks navigation back to the check page, including in embedded documents. Opening external links in the system browser is still pending. The host verifies the origin again before redeeming a link and rejects redirects. Network errors leave the saved login intact. Server startup and shutdown remain separate. Windows packaging, native macOS windows and the complete host bridge are still pending.

The `roam` Go package exposes `Choose`, `Client.Origin` and `Client.OwnerLink`. Treat owner links as secrets. POSIX clients rely on a private directory and a Unix socket. Long socket paths use Pi's hashed short links in a private `XDG_RUNTIME_DIR/pi` on Linux or the per-user temporary directory on macOS. Pi-go refuses shared directories and leaves unrelated regular files intact. Run the optional Windows WebView2 integration test with `$env:PI_TEST_WEBVIEW = "1"` and `go test -count=1 ./internal/ui/desktop`. The tests launch hidden windows in separate processes with two disposable profiles and local HTTP fixtures.

### Local command channel

Call `Client.Status(ctx)` for startup steps, worker IDs, port, version, pending configuration changes and plugin failures. `Client.Command(ctx, name, args)` sends a single JSON request. Pass nil for no arguments. Server errors return `ErrCommandFailed` without exposing the server's diagnostic text.

To embed the local control channel in a host, set `roam.Server.Status` and a map of explicitly supported `Commands`, then call `Serve(ctx, dir)` with the absolute path to a private profile directory. The host supplies the HTTP service, its status and any owner-link handler. Keep handlers safe for concurrent calls and honor cancellation. The channel accepts up to 32 simultaneous requests, with a five-second timeout and a 1 MiB request limit. Windows uses a user-only named pipe and key file. Unix requires a user-owned directory with no group or other permissions. An occupied socket path or existing Windows key blocks startup. After a crash check for a live owner before removing any stale files.

## Code mode

Use `--tools read,grep,codemode` to let the model combine read-only calls in JavaScript. `--tools +codemode` also enables the default shell and file modification tools. Scripts use a fresh QuickJS runtime with a 64 MiB heap and a default two-minute deadline. The tool accepts a JSON object with a `code` string. Individual calls through `tools` run serially and have the same side effects as direct calls. For independent reads, use `batch`. Only successful scripts persist store changes. Enable this experimental feature only in trusted workspaces.

### Parallel reads

The chat loop runs up to eight adjacent, explicitly read-only tools together. A write, a shell command or a tool without a concurrency policy waits for previous reads and completes before later reads start. Progress can interleave. The journal keeps the model's call order.

In Code Mode, `batch` accepts 1–64 steps. Each ID must be unique and each `after` entry must name a step in the same batch. The scheduler rejects a cycle, an unknown dependency or an unsafe tool before dispatch. It cancels remaining work on error. Results follow input order. Dependencies control timing and do not substitute values into arguments.

```js
const [files, module, tests] = await batch([
  { id: "list", name: "ls", args: { path: "." } },
  { id: "module", name: "read", args: { path: "go.mod" } },
  { id: "tests", name: "find", args: { pattern: "*_test.go" }, after: ["list"] }
])
text({ files, module, tests })
```

Enable all three tools with `--tools ls,read,find,codemode`. For deferred MCP tools, `tool_search` accepts `{"query":"issues","namespace":"github","limit":3}`. An empty query with a namespace browses that server. The default limit is eight and the maximum is 32. The search and Code Mode descriptions include examples for the model.

Local calls validate arguments before starting the shell or modifying files. For example, an edit can use one replacement or a list of replacements. Combining both forms fails. A local tool set keeps 16 rendered text results for files up to 50 KiB. It reopens each file and checks its content, offset and limit on every hit. Changes remain visible even if size and modification time stay the same.

## Task metrics

Use `--print` for one measured task. Supply a shell command you trust. It runs with the selected local shell after the model finishes. A disabled shell, cancellation, model error or nonzero verifier exit fails the run. The verifier never receives generated command text from the model. Project tests can execute code the model has edited. Use a disposable checkout or sandbox for untrusted projects.

```sh
pi -p --tools read,edit,bash --metrics trials.jsonl --task-id sum \
  --expected-tools read,edit --verify-command "go test ./..." "Fix TestSum"
pi metrics --k 2 trials.jsonl
```

Use `powershell` in the tools list on Windows. The metrics file is append-only JSONL. Choose a local path outside model-editable directories when using the results for evaluation. Task IDs are written as supplied. Use opaque IDs. Reports omit prompts, arguments, responses, file paths and shell output. The SDK equivalent is `metrics.Start` from `github.com/gonnafaraway/pi-go/sdk/metrics`. Pass the returned context and `task.Observe` to `chat.Prompt`, then call `task.Finish` with the task outcome, optional verifier result and optional peak RSS.

| Field | How to interpret it |
|---|---|
| `ttftMs`, `e2eMs` | From task dispatch to the first visible text delta and to completion including verification. CLI startup and report I/O are excluded. |
| `tpotMs`, `tokensPerSecond` | Estimates from the time between first visible text and completion, divided by reported output tokens minus one, and its reciprocal in seconds. Excludes calls with reported reasoning tokens, no text or fewer than two output tokens. |
| `llmCalls`, `toolLatencyMs` | Assistant attempts including agent retries, and wall time of each executed top-level tool in completion order. Transport retries are internal to a call. |
| `inputTokens`, `outputTokens`, `cacheHitRate` | Input includes cache reads and writes. The hit rate is the fraction of input tokens read from the provider cache. Unreported usage leaves totals unknown. |
| `costUsd`, `costPerSuccessfulTaskUsd` | Reported or catalog-estimated cost. The aggregate divides the cost of all evaluated runs, including failures, by verified successes. Missing prices keep the aggregate unknown. |
| `toolCallAccuracy` | Count of successful tools matching the reference name at the same position, divided by the longer sequence length. Requires `--expected-tools`. It does not evaluate argument meaning. |
| `taskSuccessRate`, `passPowerK` | Only runs with a verifier count. For each task ID with at least k runs, compute C(passes,k) / C(runs,k) and average over eligible IDs. This estimates the probability of passing all k trials. Use the same ID on fresh, independent copies of a task. |
| `recoveryRate` | Successful agent retry sequences and background stream recoveries divided by observed recovery attempts. |
| `processPeakRssBytes` | Operating system high-water mark for the Pi process on Windows, Linux and macOS. Excludes child processes and server memory. |

An unsupported measurement or missing denominator produces `null`. A completed answer alone does not count as a verified success.

## Model transport options

- The embedded desktop workspace reuses its Codex socket across turns. Switching journals, changing model or tool policy, resetting or closing the workspace drops idle state. Credentials and endpoint headers are checked per request.
- `--prompt-caching` requests ephemeral caching from Anthropic or sends a stable model and system prompt key to OpenAI. Hints apply only to the official endpoints. Cache writes may cost extra. Cache hits depend on the provider.
- `--response-continuation` explicitly enables server-side storage for the official OpenAI Responses endpoint. Use it only when your data policy permits storage. After comparing the previous inputs, tool definitions and settings, Pi sends a matching suffix with `previous_response_id`. An expired ID can trigger one full-history fallback before output. Editing the history, switching credentials or changing the session invalidates reuse. A smaller request body does not guarantee lower token billing.
- `--resume-stream` additionally requests background mode on that endpoint. A disconnect with a valid response ID and sequence number permits one GET from the last event. Replayed events are ignored, sequence gaps fail the task. This requires `--response-continuation` and a model that supports background responses. `--no-retry` disables the reconnect.
- `--complex-model MODEL` selects a registered direct model on the current provider for large `--print` arguments. The threshold is 4,096 Unicode characters, 100 line breaks or two images. Expanded `@file` arguments count. Piped stdin arrives later and does not affect the choice. An explicit `--model` wins. This local heuristic makes no classifier request and can change inference cost.

## Remote executors

The Go package `github.com/gonnafaraway/pi-go/sdk/remote` supports synchronous A2A 0.3 text messages over JSON-RPC or gRPC. Import it only in applications that need it. A normal Pi launch creates no worker or queue. Supply a trusted executor and manage authentication, TLS, listener lifetime and deadlines in your host.

```go
server, err := remote.NewServer("https://agent.example.org/invoke", execute)
if err != nil {
    return err
}
mux.Handle("/", server.HTTP())
server.RegisterGRPC(grpcServer)
```

The callback has signature `func(context.Context, remote.Job) (string, error)`. The HTTP handler serves the public agent card and `/invoke`. Reuse a client from `remote.HTTP(ctx, endpoint, httpClient)` or `remote.GRPC(ctx, target, dialOptions...)`. Call `client.Execute(ctx, job)` and close the client when finished. The supported profile accepts a single text part and returns a message. It does not implement long-lived A2A task control or file transfer.

For deferred work, `remote.OpenQueue(ctx, conn, "reviews")` uses a caller-owned JetStream connection. Submit a job with `queue.Submit`. Workers call `queue.HandleOne(ctx, execute)` and clients look up `queue.Result(ctx, id)`. Use a fresh alphanumeric, dash or underscore ID up to 128 characters and a deadline for each pull. The stream retains prompts and results on disk for up to 24 hours with a 256 MiB budget. At capacity, new publishes fail. Configure broker access and storage accordingly.

A worker publishes the result before acknowledging the job. A failed executor is eligible for redelivery, with a failure result on the fifth delivery. A crash can repeat a side effect before the result is stored. Make the executor idempotent by job ID. [Loopback tests](../sdk/remote/remote_test.go) demonstrate all three transports.

## Tool schemas

The `schema` package builds JSON Schemas and compiles validators. Use `Check` for strict checks, `Errors` for JSON Pointer locations and `Parse` for coercion on a private copy. Model tool calls are checked before dispatch, including durable tasks and nested codemode calls. Validators support local references. External schema loading is disabled.

## Evaluations

`pi evals` runs the paired Docker evaluation. It requires a trusted checkout of the original Pi repository, Docker with Linux containers, a new output directory and a separate evaluation-only `auth.json` outside the build context. The selected images receive the entire auth file read-only. Running these tests can incur model charges. Session artifacts may contain sensitive text.

```sh
pi evals --repo ../pi-reference --auth ../eval-auth.json --artifacts ../eval-run --provider openai --model gpt-4o --runs-per-variant 2
```

The runner builds both original documentation variants, rejects identical image IDs, compares the discovered cases in both images and runs each selected case in a fresh container. Each observation is synced to disk before the next task. The output includes `protocol.json`, `expected-runs.json`, `observations.jsonl`, saved sessions when present, `report.json` and `report.txt`. The CLI prints paired deltas, coverage and reasons for blocked comparisons. It exits with a nonzero status if any pair is blocked. These images run the upstream evaluation harness. The comparison measures the impact of its documentation. The [CLI benchmarks](../benchmarks/README.md) compare Pi with pi-go. Local tests use a simulated Docker command and real Vitest JSON structures.

Use the Go `evals` package to parse discovered cases with `Discover`, build a counterbalanced plan with `Plan`, call `Execute` with your own isolated runner, then call `Summarize` with the original plan and observations. Failed runs are recorded and execution continues unless the context is cancelled. Missing or duplicate observations suppress aggregate pass rates for the affected set. The test fixture compares the plan and schema v3 report against upstream Pi.

## MCP tools

The fullscreen terminal starts configured MCP servers in the background. Open `/mcp` to watch a server move from `connecting` to its live state. The first prompt waits up to ten seconds in total for servers with direct tools. Other requests can proceed while slower servers connect. A search or resource call waits for pending listings and a named MCP call waits only for its server. In code mode, a computed name like `tools["mcp__" + server + "__read"]` resolves when the script accesses the property. Namespace searches wait for that server. Reading `ALL_TOOLS`, enumerating `tools` or searching without a namespace waits for the full listing. The same include and exclude rules apply. The model sees the revised prompt at the next tool boundary. Disabling a pending server or closing the session cancels its connection. Print and RPC startup retain synchronous configuration errors.

The public [MCP client](../sdk/mcp/client.go) lists and calls tools, reads resources, lists URI templates, and lists and renders prompts. List methods follow all pages. Calls and reads return the original JSON result so consumers can preserve binary content and server-specific fields.

```go
client, err := mcp.Dial(ctx, mcp.Options{
    URL: endpoint,
    Watch: mcp.Changes{Prompts: true, Resources: true},
})
if err != nil {
    return err
}
defer client.Close()
prompts, err := client.ListPrompts(ctx)
```

Import `github.com/gonnafaraway/pi-go/sdk/mcp`. The connection lives until `Close` or cancellation of the supplied context. The SDK treats headers and environment overrides as literal strings. A child process inherits its parent's environment. SDK workspace sharing requires `ShareRoots: true`. The CLI configuration default is described below.

Register trusted callbacks by exact method name in `Options.RequestHandlers`. A handler receives a context and raw JSON parameters and returns a JSON result. It can answer an incoming stateful request or one item in a stateless `input_required` response. Handlers can run concurrently. Honor cancellation and avoid calling back into the same client from a handler. Stdio and HTTP streams accept cancellation by request ID while an input is pending. Local error details stay out of JSON-RPC replies. `Options.ExtensionResults` maps additional stateless result types to callbacks returning the next `requestState` string. The 16-round limit applies to both kinds of continuation.

For a dynamic bearer token, supply `Options.AuthProvider.Token`. The optional `OnUnauthorized` callback receives the rejected token and challenge headers after a 401 or a 403 with `insufficient_scope`. The transport requests a fresh token and retries the same body once. It never retries an ambiguous tool call after a network failure. Session shutdown reuses the most recent token. Callbacks may run concurrently, so coordinate token updates and keep credentials out of logs.

Receive from `client.Changes()` and list each flagged catalog again. The channel combines unread changes. On stateless servers the client requests the selected notification types and accepts only those acknowledged for that subscription. A reconnect invalidates acknowledged lists. For stateful HTTP connections, the SDK also listens between calls on a GET stream and resumes it with `Last-Event-ID` when available. Servers that reject GET can still send notifications on active requests. To track specific resources, set `Options.ResourceSubscriptions` to the exact URIs. Each batch from `client.ResourceUpdates()` lists changed URIs in request order. Read the current contents using `client.ReadResource(ctx, uri)`. The client coalesces duplicates and reports all acknowledged URIs after reconnecting. On older servers, dialing registers each distinct URI through `resources/subscribe` and requires the `resources.subscribe` capability. Closing the session drops its subscriptions.

If a stateless server explicitly rejects a call with header mismatch `-32020`, both the CLI and SDK refresh the tool schemas and retry once if the same tool remains available. Network failures and other error codes do not trigger this retry.

On `notifications/tools/list_changed`, pi-go reloads every page from the affected server. It continues serving the previous complete list until the replacement passes validation. Exclusions, hidden tools and deferred discovery still apply. The stdio client listens between requests. HTTP notifications are handled on active response streams. Stateless servers advertising `tools.listChanged` also get a dedicated `subscriptions/listen` request over stdio or HTTP. The client retries a short-lived subscription after 1, 5 and 30 seconds. On a new acknowledgement it reloads the catalog to recover missed changes. A declined filter stops this subscription.

When a stateful HTTP server supplies event IDs and an answer stream drops, pi-go requests the remaining events with `Last-Event-ID`. It never repeats the tool POST. A missing cursor, expired session or stateless protocol ends the affected call. The reconnect test interrupts a response twice and returns one temporary HTTP 503. It verifies one tool invocation, three resume requests and one final result.

Use `pi mcp add docs --url https://example.com/mcp --bearer-token-env-var DOCS_TOKEN` or `pi mcp add files -- my-server --stdio`. Add `-l` to write project configuration. `pi mcp remove files` removes one entry. Neither operation connects to a server. `pi mcp list --json` connects to enabled servers, skips untrusted project configuration, and exits with an error on connection failure. For a server using OAuth, omit the Authorization header and run the following commands in a build from this checkout.

```sh
pi mcp add docs --url https://example.com/mcp
pi mcp login docs --timeout 300
pi mcp list
pi mcp logout docs
```

In full-screen chat, `/mcp` opens a searchable server menu. Select a connected server to inspect tool names, descriptions and exposure. Esc returns to the previous selection and filter. Use `/mcp list` for text output. Neither view starts another copy.

At the start of a turn, an interactive chat checks the shared MCP credential store for sign-in, a replacement token or sign-out. It reconnects the affected server using its trusted settings and updates the tools visible to the model. If the server requires authentication after sign-out, its tools disappear. Other connections stay open. The check reads the shared store once per turn. Reconnecting can require additional reads.

Select **Change tool exposure** to make tools available through scripts (`codemode`), discoverable through `tool_search` (`deferred`) or visible to the model immediately (`direct`). Per-tool rules take precedence. The change reuses the current inventory without restarting the server.

**Enable** and **Disable** update the server's configuration file. In a trusted project, a global server can also be enabled or disabled for just that project. The override in `.pi/mcp.json` contains only the settings you change. Connection details stay in the global file. If the server definition changed since startup, the editor asks you to reload first.

Use `/mcp login docs`, `/mcp logout docs` or `/mcp reconnect docs` between turns. Omit the name to choose a server. An unavailable server leaves the other servers usable. Reconnecting refreshes the tool list and prompt using the configuration trusted at startup. Use `/reload` to pick up configuration changes. Scripts and print mode still report startup errors immediately.

An explicit login prints the authorization URL. An interactive terminal also tries to open HTTPS authorization links in the default browser. Use `pi mcp login docs --no-browser` to skip automatic launch. The callback listens on loopback only. If the browser runs on another machine, paste the complete redirect URL into the hidden prompt and press Enter. Avoid sharing the redirect URL or putting it in your shell history. When stdin is redirected, only the loopback callback is available. Sign-in uses S256 PKCE, checks the callback state and issuer, and reconnects to count available tools. Ordinary tool calls never prompt. They can reuse a saved token and refresh it once on a 401. Use `-l` to require a server from a trusted project. Credentials always stay in the user agent directory's `mcp-auth.json`, keyed by server name and URL. Logout removes the local entry. Revoke any grants at the provider separately.

For a registered client, set `--oauth-client-id` and optionally `--oauth-callback-port`. Without an ID, pi-go requests dynamic registration under its own name. Use `--oauth-client-registration cimd` only for servers that support Pi's public client metadata documents. The client secret setting is stored as supplied in `mcp.json`. Keep secrets out of project files and shell history. Use HTTPS for all endpoints except local loopback fixtures.

Pass `--mcp-config path/to/mcp.json` to connect to trusted stdio or HTTP servers. The file format is `{"mcpServers":{"demo":{"command":"my-server","args":[]}}}`. Servers inherit the environment and run with your permissions. Server tools use names like `mcp__demo__NAME`. By default they are callable inside codemode. Set `exposure` to `direct` to declare them immediately, `deferred` for discovery through `tool_search`, or `hidden` to block them. Use `toolExposure` for exact names or ordered wildcard overrides. Search results remain available on the current session branch. Use `--exclude-tools 'mcp__demo__delete*'` to block calls from both the model and scripts. Use `--no-mcp` or `--no-tools` to prevent server startup. An explicit configuration replaces discovered MCP files. If a stdio server stops, use `/mcp reconnect NAME` between turns.

For a remote server use `{"mcpServers":{"docs":{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer ${DOCS_TOKEN}"}}}}`. Configure secrets in environment variables. HTTP redirects are refused. Servers advertising resource support expose `list_mcp_resources`, `list_mcp_resource_templates` and `read_mcp_resource`. Each server can specify `timeout` in seconds (default 60). During a tool call, a numeric progress notification with its matching token restarts the idle timer over stdio or HTTP streaming. An earlier caller deadline still applies. The default protocol attempts `initialize` and falls back to `server/discover` on rejection. Set `"protocol":"2026-07-28"` on a server to start with stateless discovery.

MCP text over 20 KiB keeps its beginning and end. The preview includes a path to the full text. Binary resources go to separate `pi-mcp-*` files in the OS temporary directory. Text, JSON and XML-based MIME types are decoded inline, images use the attachment pipeline and audio appears as a short placeholder. Temporary files can contain private server data and remain until removed. Treat them as untrusted.

Inside codemode, `await tools.mcp__docs__lookup(args)` returns the complete server result without top-level `_meta`. Inspect `content`, `structuredContent` and `isError` before displaying the data. A tool-level error still returns a result to the script. Protocol errors reject the call. Extension hooks can block the call or replace the result. A hook that replaces `content` also clears the old structured data unless it supplies a replacement.

Configured MCP servers can ask for `roots/list`. By default this shares the working directory's name and file URI, including with HTTP servers. Set `"shareRoots": false` on a server to withhold it. The client also answers `ping`. Stateless `tools/call`, `resources/read` and `prompts/get` can request these inputs in up to 16 rounds. Each round carries the server's request state and a fresh progress token. Unknown input methods stop the request.

For stateless HTTP, `x-mcp-header` on a string, integer or boolean input property mirrors the value in a `Mcp-Param-*` request header. Nested properties and nullable primitives are supported. Invalid annotations and case-insensitive name collisions exclude the tool. A proxy can log these headers. Avoid putting secrets in annotated parameters.

## Go API

```go
journal, history, err := pi.OpenSession("") // in memory
if err != nil { return err }
tools, err := pi.LocalTools("read,grep,find,ls")
if err != nil { return err }
model := pi.Client{
    HTTP: &http.Client{Timeout: 2 * time.Minute},
    Provider: "openai", BaseURL: "https://api.openai.com/v1",
    Key: os.Getenv("OPENAI_API_KEY"), Model: "gpt-4o-mini",
    System: "Explain the repository.",
}
agent := pi.New(model, tools, journal, history)
return agent.Prompt(ctx, "Find the entry point", func(e pi.Event) {
    if e.Type == "message_update" { fmt.Print(e.Delta) }
})
```

Import `pi "github.com/gonnafaraway/pi-go/sdk/agent"`. Supply your own `Model`, `Tools` or `Journal` implementations for alternative transports or storage. Use one goroutine per conversation.

A Go tool can call `pi.ReportToolProgress(ctx, "Indexed 12 files")` before returning from `Execute`. The terminal shows the latest update. SDK callbacks, extension observers, JSON and RPC receive `tool_execution_update` with `toolCallId`, `toolName`, `args` and `partialResult.content`. Only the final result enters the conversation. MCP updates arrive during the call. JavaScript tools can call `onUpdate`, with updates delivered in order when their synchronous invocation settles.

Large shell outputs are truncated to their tail. The full output is retained in a private temporary file and its path is returned to the model. Remove these files when no longer needed, especially if commands printed secrets. In Git working trees, search uses Git to filter ignored untracked files. When Git is unavailable or the directory is outside a worktree, `find` also reads local `.gitignore` files within the search root. Other searches can include ignored files in that case.

`find` matches `src/*.ts` only in the root's `src` directory. Use `**/src/*.ts` to include other directories named `src`. A lowercase pattern ignores case. `grep` accepts a negated glob such as `!*.generated.go` and includes the requested context after the last match. Both tools check for an extra match before reporting that a result limit cut off the output.
