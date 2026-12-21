# Contributing to pi-go

Use Go 1.26 with the latest patch and golangci-lint v2.14.0. Work in a trusted checkout with an isolated agent directory for integration tests.

## Start small

Pick a behavior from the [compatibility notes](docs/port.md). Include the upstream revision, a minimal input and the expected output. For a bug fix, add a test that fails on the previous behavior. For a performance change, report the OS, versions, samples and allocations.

## Where code belongs

| Change | Location |
|---|---|
| Compose the CLI and inject dependencies | `cmd/pi` and `internal/api/app` |
| Define messages, model data and provider-neutral rules | `internal/api/domain` |
| Manage turns, cancellation, compaction and selection | `internal/api/usecase/chat` |
| Translate terminal, print and RPC input | `internal/api/transport` |
| Persist sessions and settings | `internal/api/repository` |
| Connect providers, tools and extensions | `internal/api/integration` |

The structure adapts [go-arch-template](https://github.com/gonnafaraway/go-arch-template) to a local executable. Follow the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md). Define interfaces at the point of use, keep ownership of slices and maps explicit, and wrap errors with context. The linter checks dependency direction and rejects imports between transports.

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

Run `node benchmarks/cli.mjs --demo` from the repository root with Node.js 22+ to check the README examples without a provider key. The initial failing test is intentional. The command must exit successfully.

On Windows the race detector needs a supported C compiler. With LLVM-MinGW installed, set `$env:CC = 'clang'` and `$env:CGO_ENABLED = '1'` in PowerShell. Use `make bench` for local benchmarks and the [benchmark guide](benchmarks/README.md) for paired checks against the original Pi.

## Release verification

Finish each verified iteration with a new annotated semantic version tag on the tested commit. Keep published tags immutable. Record the test environment and any skipped checks in the [verification notes](docs/verification.md).

Run `bash scripts/release.sh v0.2.0 dist` from a clean checkout on Linux or WSL with Go, Bash, GNU tar, coreutils and Python 3. Use the target tag and a new output directory. The script builds six archives and verifies `SHA256SUMS`. In the output directory run `sha256sum --check SHA256SUMS`. On Windows compare `Get-FileHash -Algorithm SHA256 <archive>` with the corresponding entry.

[CI](.github/workflows/ci.yml) runs lint, tests and packaging on pull requests and main. Only a pushed stable `vX.Y.Z` tag can publish a release. The publishing job checks the six archives before making the draft visible. Contact a maintainer privately about security issues. Never put secrets in issues, logs or pull requests.
