# Contributing to pi-go

Use Go 1.26 with the latest patch and golangci-lint v2.14.0. Work in a trusted checkout with an isolated agent directory for integration tests.

## Start small

Describe the behavior you want to change. Include the upstream revision, a minimal input and the expected output. For a bug fix, add a test that fails on the previous behavior. For a performance change, report the OS, versions, samples and allocations.

## Where code belongs

The repository has one Go module. The single executable starts in `cmd/pi`. Public Go imports begin with `github.com/gonnafaraway/pi-go/sdk/`. Put implementation code under `internal` and keep public functions as direct calls into that tree. Declare caller-implemented agent interfaces in `sdk/agent/contracts.go`. Use aliases for shared values, concrete types and generic types where identity must be preserved.

| Responsibility | Location |
|---|---|
| Start a process and translate its exit status | `cmd/pi` |
| Expose the Go API to external callers | `sdk` |
| Wire dependencies and select a mode | `internal/app` |
| Parse flags and load profile, catalog and provider data | `internal/config` |
| Define messages, models, Chord history and execution errors | `internal/domain` |
| Select models, run conversations, validate schemas, apply replica updates, plan evaluations and advance tasks | `internal/usecase` |
| Prepare coding sessions, route models and schedule durable work | `internal/service` |
| Save sessions, settings, Chord folders and checkpoints | `internal/repository` |
| Apply SQLite migrations | `internal/storage` |
| Render the command line, terminal and Windows window | `internal/ui` |
| Handle RPC, desktop HTTP requests and Pi execution operations | `internal/handlers` |
| Create HTTP clients and communicate over the Pi execution protocol | `internal/transport` |
| Check behavior through the entry point | `internal/acceptance` |
| Connect to providers, MCP, Radius and SSH | `internal/integration/external` |
| Run tools, Docker, file watches, pseudo-terminals, Pi Roam IPC and telemetry | `internal/integration/local` |

For example, the SSH adapter validates a target and resolves the launch command. The execution protocol starts it on demand. The terminal imports file search directly. It can complete a path without depending on the daemon.

The layout adapts [go-arch-template](https://github.com/gonnafaraway/go-arch-template) to local executables. Follow the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md). Define interfaces where they are consumed. Keep ownership of maps and slices explicit. Wrap errors with context.

The linter restricts domain and use-case imports, forbids dependencies between transports and prevents production code in `cmd` or `internal` from importing the SDK. `go test ./internal/architecture` checks command entry points and SDK forwarding functions across platforms. Put public contract tests in the external test package alongside its SDK facade. Keep tests of private implementation details with their internal package.

## Verify the change

```sh
go mod tidy -diff
go mod verify
golangci-lint fmt ./...
go vet ./...
golangci-lint run ./...
go test -count=1 ./...
go test -race -count=1 ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
```

Run `node internal/acceptance/testdata/cli.mjs --demo` from the repository root with Node.js 22+ to check the README examples without a provider key. The initial failing test is intentional. The command must exit successfully.

On Windows the race detector needs a supported C compiler. With LLVM-MinGW installed, set `$env:CC = 'clang'` and `$env:CGO_ENABLED = '1'` in PowerShell. Use `make bench` for local benchmarks. Package-specific JavaScript fixtures live under each package’s `testdata` directory. The [end-to-end runners](internal/acceptance/testdata) include RPC, CLI and local model checks. The [v0.6.2 measurements](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.2) include the setup and raw results.

## Release verification

Finish each verified iteration with a new annotated semantic version tag on the tested commit. Keep published tags immutable. Describe the test environment and any skipped checks in the release notes. Attach measurements to the release.

Run `bash scripts/release.sh v0.6.2 dist` from a clean checkout on Linux or WSL with Go, Bash, GNU tar, coreutils and Python 3. Use the target tag and a new output directory. The script builds six archives and verifies `SHA256SUMS`. In the output directory run `sha256sum --check SHA256SUMS`. On Windows compare `Get-FileHash -Algorithm SHA256 <archive>` with the corresponding entry.

[CI](.github/workflows/ci.yml) runs lint, tests and packaging on pull requests and main. Only a pushed stable `vX.Y.Z` tag can publish a release. The publishing job checks the six archives before making the draft visible. Contact a maintainer privately about security issues. Never put secrets in issues, logs or pull requests.
