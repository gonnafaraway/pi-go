# Local performance comparison

Run `make bench` at the module root, or run the Go command below. For comparison, point the Node runner at an isolated npm directory and an upstream source checkout. Measurements require no provider keys or external network access. The CLI test uses a loopback server.

```sh
go test -run '^$' -bench 'Benchmark(AgentTurn|Replay|CatalogSearch)$' -benchmem -benchtime=350ms -count=3 ./sdk/agent ./internal/domain/chord/delta ./internal/domain/catalog
npm install --prefix ../pi-bench --ignore-scripts --save-exact @earendil-works/pi-agent-core@1.10.0 @earendil-works/pi-ai@1.10.0
git clone https://github.com/earendil-works/pi ../pi-reference
git -C ../pi-reference checkout b26feb748c83e678aecd1945bf9706cde0b2b278
node --experimental-transform-types benchmarks/upstream.mjs ../pi-bench ../pi-reference
```

## Live local models

The [full report](live-results.md) covers 90 independent CLI launches on Windows x64, with a Ryzen 9 7900X, Node.js 22.23.2 and [llama.cpp b13583](https://github.com/ggml-org/llama.cpp/releases/tag/b13583) (commit `3432cc9af`). The [input measurements](live-0.6.1.jsonl) contain numeric observations and verdicts. The runner does not store prompts, reply bodies, credentials or paths in the results. The only model requests went to loopback. Hosted inference and the following [scripted comparison](#current-cli-comparison) have different timing characteristics.

### Recreate the run

Use the Windows CPU build of llama.cpp. Download [Qwen3 0.6B Q8_0](https://huggingface.co/Qwen/Qwen3-0.6B-GGUF) and [Qwen3 1.7B Q8_0](https://huggingface.co/Qwen/Qwen3-1.7B-GGUF). The SHA-256 digests of the measured GGUF files are `9465e63a22add5354d9bb4b99e90117043c7124007664907259bd16d043bb031` and `061b54daade076b5d3362dac252678d17da8c68f07560be70818cace6590cb1a`, respectively.

Start one server per model in separate terminals. Each server needs its own writable slot directory. The private slot reset API must stay on loopback. Use dedicated processes because the runner clears slot 0 before every trial.

```sh
mkdir kv-small kv-large
llama-server -m Qwen3-0.6B-Q8_0.gguf --alias qwen3-0.6b --host 127.0.0.1 --port 19161 -c 8192 -ngl 0 -np 1 -t 8 -tb 8 --jinja --reasoning off --no-webui --metrics --slots --cache-ram 0 --slot-save-path kv-small --temp 0 --seed 42
llama-server -m Qwen3-1.7B-Q8_0.gguf --alias qwen3-1.7b --host 127.0.0.1 --port 19162 -c 8192 -ngl 0 -np 1 -t 8 -tb 8 --jinja --reasoning off --no-webui --metrics --slots --cache-ram 0 --slot-save-path kv-large --temp 0 --seed 42
```

Extract the [v0.5.0](https://github.com/gonnafaraway/pi-go/releases/tag/v0.5.0) and [v0.6.0](https://github.com/gonnafaraway/pi-go/releases/tag/v0.6.0) binaries and verify them against each release's SHA256SUMS. The runner uses PowerShell 7 on Windows to sample peak working sets. Other platforms leave memory blank. Choose new output filenames. Run from a clean account or isolated environment and use only trusted models.

```sh
npm install --prefix ../pi-bench --ignore-scripts --save-exact @earendil-works/pi-coding-agent@1.10.0 @earendil-works/pi-agent-core@1.10.0 @earendil-works/pi-ai@1.10.0
node benchmarks/live.mjs ../pi-bench ../v0.5.0/pi.exe ../v0.6.0/pi.exe trials.jsonl 3
node benchmarks/live-report.mjs trials.jsonl report.md
node benchmarks/live.mjs ../pi-bench ../v0.5.0/pi.exe ../v0.6.0/pi.exe batch.jsonl 1 batch
```

To regenerate the main tables from the committed data, run `node benchmarks/live-report.mjs benchmarks/live-0.6.1.jsonl`. The report rejects duplicate, incomplete or missing trial groups.

### Trial design

- We used the [same five prompts and file contents](live.mjs) for each CLI. The three repetitions rotate which client starts first. Each trial has a fresh profile and project at the same path within the run. Paths and generated instructions may vary between invocations. Both model processes stay loaded. KV reuse is possible only within a trial.
- The [loopback proxy](live.mjs) sets temperature 0, seed 42, a 144-token generation limit and streaming usage. It forwards each client's actual system prompt, schemas, messages and model output. Each task allows five model calls and a 90-second client timeout. The retry task receives one HTTP 503 with Retry-After before generation. It tests recovery before output. Stream recovery has its own [protocol probe](../docs/verification.md#live-optimization-checks).
- `answer` asks for six exact words. `read` asks for a code in a file. `pair` requires two ordered reads. `repair` asks for the corrected return statement from a broken Go function. `retry` asks for READY. Only read access is enabled for file tasks. No generated shell command or code change is needed. The separate Code Mode diagnostic enables only read and codemode in its temporary profile.
- Success requires a zero exit, exact trimmed text, and every expected tool name and resolved path in order without extra calls or errors. The substring column checks for the target text even when the answer adds prose. Tool accuracy counts matching successful positions divided by the sum of the longer sequence lengths. It is stricter than the native name-only metric.
- Pass^3 is the share of model/task groups with three successes in three attempts. These are repeatability checks at fixed seed on ten groups. They do not measure independent samples of model capability. Common successes compare the same model, task and repetition with passing results from all three clients, excluding deliberate failures.
- TTFT runs from process launch to the first non-empty assistant text delta observed on stdout. End-to-end time ends when the process closes. Tool time spans the external start and end events, including event buffering and dispatch. It does not isolate filesystem performance. Peak memory is the median Windows peak working set sampled every 5 ms, excluding inference servers, sampler and children.
- Server TPOT divides total llama.cpp decode milliseconds by the number of generated token intervals, summing `predicted_n − 1` over responses with two or more tokens. Throughput is the reciprocal in seconds. Token counts are server totals. Cached share divides reused tokens by all input tokens. HTTP requests include injected failures. Recovery requires a completed model request and a clean client exit. There was no API bill. No electricity or depreciation estimate is available.
- The [six supplemental Code Mode runs](live-batch-0.6.1.jsonl) are deliberately separate. Each client saw a request for the same specific `batch()` program with an `after` dependency. The runner checked that the model saw both tools. Qwen3 1.7B with Go 0.6.0 executed the exact script and returned both codes plus explanatory text. None of the six met both the exact script and exact final format. One run per combination is insufficient for a latency ranking.

## Current CLI comparison

The README uses `849c9f6` against Pi 1.10.0, Node.js 22.23.2 and Go 1.26.12 on a Ryzen 9 7900X. The [file read](#cli-file-read) and [project repair](#cli-project-repair) runners alternate execution order and use one warm-up followed by 11 processes for each CLI. For [Ubuntu under WSL](#ubuntu-cli-measurements), the executables and fixtures live on the Linux filesystem. The repair task runs `go test` before and after the edit. The measurements include local inference fixtures, shell startup and the compiler when used. They exclude hosted inference time.

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 441.37 | 426.21, 434.98, 438.16, 438.56, 440.76, 441.37, 442.40, 451.77, 461.58, 462.93, 465.17 |
| Windows | Read | pi-go | 55.53 | 52.66, 52.82, 53.78, 54.97, 55.47, 55.53, 55.85, 57.10, 58.64, 58.70, 59.33 |
| Windows | Repair | Pi 1.10.0 | 2935.09 | 2831.36, 2873.80, 2873.93, 2912.86, 2913.04, 2935.09, 2945.34, 2945.88, 2957.67, 2967.79, 2976.45 |
| Windows | Repair | pi-go | 2484.86 | 2412.59, 2425.18, 2450.82, 2455.25, 2482.69, 2484.86, 2492.56, 2519.57, 2561.52, 2563.89, 2633.00 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 307.59 | 302.12, 306.21, 306.37, 306.99, 307.11, 307.59, 308.17, 311.57, 323.26, 329.21, 329.93 |
| Ubuntu (WSL) | Read | pi-go | 37.62 | 35.23, 35.59, 36.40, 36.84, 36.85, 37.62, 37.99, 38.00, 38.60, 39.75, 39.85 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 639.45 | 628.00, 630.98, 635.96, 636.60, 639.13, 639.45, 641.59, 649.88, 656.80, 663.29, 672.50 |
| Ubuntu (WSL) | Repair | pi-go | 396.12 | 383.31, 389.56, 390.83, 393.20, 396.09, 396.12, 398.82, 403.61, 405.16, 407.16, 417.49 |

## Virtual model handoff

Run `node benchmarks/virtual-models.mjs <npm-prefix> <go-binary>` with Pi 1.10.0 installed under the prefix. One isolated extension selects two loopback providers with distinct test credentials. Each CLI starts a session and the other resumes it with the same session ID. Keep explicit test journals outside the agent directory. Pi moves top-level JSONL files into its sessions directory on POSIX before handling the requested path. Both directions must produce one model selection, three physical replies (fast, deep, fast) and three successive state entries. The provider omits usage to exercise replay of these responses in Pi.

## MCP configuration compatibility

`TestRegistrationValidation` checks 44 stdio, HTTP, exposure, timeout and OAuth fixtures. With `PI_TEST_PI_NPM` pointing to the Pi 1.10.0 installation directory, run `go test -count=1 -v ./internal/integration/external/mcp -run TestRegistrationValidation`. [The reference runner](mcp-config.mjs) passes the same JSON to Pi's `validateMcpServerConfig`. All 44 accept or reject decisions agreed. This test opens no connections. It excludes provider credential delegation, mixed transports and timeouts above the Go limit of 24 hours.

## MCP output compatibility

`PI_TEST_PI_SOURCE=../pi-reference go test ./internal/integration/external/mcp -run '^TestModelContentAgainstPi$' -count=1` executes [the reference converters](mcp-output.mjs) from the pinned Pi checkout. Seven inputs cover an audio placeholder and unknown blocks, resource links, textual blobs, binary files, the exact 20 KiB boundary, multibyte text with images, and trailing newlines. Tests compare model-facing blocks and saved bytes. The paired run keeps all files in memory. Separate Go tests check local file permissions, write failures and ordered extension hooks.

## Chord pages and text expressions

With `PI_TEST_PI_SOURCE` pointing to the pinned Pi checkout, run `go test -count=1 -v -run 'PageAgainstPiSQLite|ReplacePrefixAgainstSQLite' ./internal/usecase/replica`. The [Node fixture](chord-page.mjs) runs Pi's `TableSql` and `readPage` with SQLite. The same 15 rows, four filters including the unfiltered case, two directions and a limit of three produced 24 identical pages including the continuation tokens. Every continuation from Go was consumed by Pi. A separate set of seven subjects and five prefixes checks SQLite's treatment of NULL, zero bytes and Unicode in `substr`.

## Chord list filter

`BenchmarkInArrayScan` compiles a 512-element integer condition and filters 4,096 rows, including 512 matches. The old loop compared every candidate against the list. Lists longer than eight values now use a hash index. On Windows amd64 with Go 1.26.12 and the same Ryzen 9 7900X, the median fell from 8,535,967 to 86,986 ns per scan. Bytes allocated per scan grew from 64 to 27,384. This measures a local table operation within Go.

```sh
go test ./internal/usecase/replica -run '^$' -bench '^BenchmarkInArrayScan$' -benchmem -count=7 -benchtime=250ms
```

To reproduce the baseline, copy only `internal/usecase/replica/filter_benchmark_test.go` into a checkout of `4d0d3c6`. The samples below include the cost of constructing the index.

| Revision | Samples in ns/op |
|---|---|
| `4d0d3c6` | 8313303, 8385169, 8535967, 8434053, 8742589, 9068192, 8770600 |
| Indexed | 85618, 85824, 88144, 86986, 90588, 87178, 85638 |

## Release comparison

The previous comparison used `53d09d0` against Pi 1.10.0 on a Ryzen 9 7900X, Node.js 22.23.2 and Go 1.26.2. The release archives are rebuilt with Go 1.26.12 and an updated OAuth dependency. We benchmarked ordinary local builds of the CLI. The timings are independent of the packaging process.

Follow the [file read](#cli-file-read) and [project repair](#cli-project-repair) instructions below with `53d09d0` in place of `a3bc13a`. Use the same revision of the runner for both programs. The [Ubuntu instructions](#ubuntu-cli-measurements) use the Linux filesystem in WSL for the executables and fixtures. Each program ran one warm-up and 11 measured processes. Samples are sorted, in milliseconds.

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 367.65 | 356.07, 357.79, 361.19, 361.78, 363.73, 367.65, 367.77, 368.58, 369.61, 375.35, 378.22 |
| Windows | Read | pi-go | 40.05 | 38.60, 38.72, 39.14, 39.27, 39.31, 40.05, 40.09, 40.39, 40.46, 40.66, 46.55 |
| Windows | Repair | Pi 1.10.0 | 2395.69 | 2305.91, 2318.41, 2325.19, 2387.10, 2393.12, 2395.69, 2405.29, 2415.44, 2416.02, 2445.23, 3500.97 |
| Windows | Repair | pi-go | 2057.56 | 1898.70, 2001.85, 2011.56, 2021.36, 2030.53, 2057.56, 2070.38, 2075.91, 2096.13, 2097.43, 2160.75 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 250.37 | 244.76, 245.40, 247.43, 248.53, 248.64, 250.37, 256.95, 257.30, 258.16, 259.19, 260.52 |
| Ubuntu (WSL) | Read | pi-go | 30.06 | 28.82, 29.43, 29.67, 29.77, 29.93, 30.06, 30.07, 30.13, 30.17, 30.82, 32.57 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 518.69 | 500.86, 504.23, 504.52, 504.55, 508.13, 518.69, 520.15, 521.46, 525.43, 529.81, 538.97 |
| Ubuntu (WSL) | Repair | pi-go | 306.09 | 299.88, 301.34, 303.44, 303.79, 305.45, 306.09, 307.67, 310.82, 311.22, 313.75, 316.98 |

The tables below retain earlier runs, including their original revision numbers.

## Chord synchronization fixtures

Run `node --experimental-transform-types benchmarks/chord-sync.mjs ../pi-reference` from the repository root with the pinned Pi checkout. The script imports the original Chord encoder and decoder, resolves the two workspace dependencies from that same checkout, verifies all four round trips and rewrites the binary fixtures in `internal/usecase/replica/testdata`. Run `go test -count=1 ./internal/usecase/replica` to check snapshot import, incremental edits, retransmission and rejected input. The mixed table and document fixtures include two commits. Tests exercise composite keys, JSON cell versions, column edits, filtered changes and rollback on a mismatched write count.

## CLI file read

Use the runner in this checkout and a Go binary from the revision you want to measure. For the recorded comparison, build `a3bc13a` in a separate directory. On Windows, use `pi.exe` in both commands that reference the executable.

```sh
npm install --prefix ../pi-bench --ignore-scripts --save-exact @earendil-works/pi-coding-agent@1.10.0
git worktree add --detach ../pi-go-measured a3bc13a
go build -C ../pi-go-measured -o ../pi-bench/pi ./cmd/pi
node benchmarks/cli.mjs ../pi-bench ../pi-bench/pi
```

The runner uses the npm CLI bundle directly with Node and starts the Go binary directly. Each run has a fresh process, an isolated profile per implementation, a temporary working directory and a single available tool (`read`). Both clients start offline, with discovery and session persistence disabled. The loopback server requests `input.txt`, checks the returned call ID and file marker and sends `pong`. The runner checks that the process exits successfully with that text and exactly two requests. No model credentials are inherited.

The timer starts just before process creation and stops after exit. The server and fixture are created outside the timed interval. After one warm-up per client the runner alternates launch order. This measures startup with warm filesystem caches and includes local HTTP, tool execution, output and shutdown. It does not measure interactive rendering, npm wrapper overhead, the upstream Bun executable or hosted inference.

Windows amd64, Ryzen 9 7900X, Node 22.23.2 and Go 1.26.2. Each row lists all 11 measured times in milliseconds, sorted.

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 377.83 | 366.40, 370.91, 373.15, 373.90, 376.00, 377.83, 382.66, 384.15, 388.37, 388.99, 394.87 |
| pi-go `a3bc13a` | 41.95 | 39.67, 40.54, 40.77, 40.89, 40.92, 41.95, 42.01, 42.05, 42.30, 42.45, 42.74 |

## CLI project repair

Use the same binary and npm installation as the file read test. The additional `repair` argument selects a temporary Go module with an incorrect subtraction in `sum.go`. The CLI has three tools available, `read`, `edit` and the platform shell (PowerShell on Windows, Bash elsewhere).

```sh
node benchmarks/cli.mjs ../pi-bench ../pi-bench/pi repair
```

The fixture resets the source before each timed process. The server verifies five requests including the four tool results, in order. It requires a failing `go test -count=1 -v .` with the expected assertion, a read containing the incorrect source, an edit naming the target and a passing run of the same test. After exit the runner checks the entire corrected file and the final reply. Both clients use the same local build cache with Go module downloads disabled. The timer includes both shell launches and both test runs. Fixture setup and the final file check are outside the timed interval.

One warm-up and 11 timed processes per client, alternating launch order. Same Windows machine, Node and Go versions as above. Times are in milliseconds, sorted.

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 2415.10 | 2377.85, 2396.63, 2399.26, 2402.12, 2409.81, 2415.10, 2421.34, 2431.00, 2432.73, 2443.74, 2455.01 |
| pi-go `a3bc13a` | 2064.08 | 2028.36, 2036.64, 2043.73, 2045.43, 2054.51, 2064.08, 2076.68, 2083.23, 2084.09, 2125.05, 2218.97 |

An attempted run on `b8e2e40` failed during the repair warm-up. Go requested a summary while all messages still fit the recent-history budget. The fixture rejected that extra request. Revision `fede632` fixed the automatic compaction boundary and both scenarios were rerun with the original fixture. The failed run is excluded from paired comparisons.

### Earlier CLI repair runs

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 2337.61 | 2306.96, 2312.43, 2321.41, 2331.99, 2333.57, 2337.61, 2338.15, 2341.90, 2341.97, 2351.18, 2382.43 |
| pi-go `d3c9b76` | 1984.86 | 1927.50, 1958.69, 1964.08, 1978.67, 1979.73, 1984.86, 1987.90, 2016.20, 2022.78, 2058.61, 2111.14 |
| Pi 1.10.0 (Node) | 2326.58 | 2288.96, 2306.50, 2311.54, 2321.19, 2326.10, 2326.58, 2327.78, 2333.61, 2361.39, 2363.05, 2381.48 |
| pi-go `38914c9` | 1988.37 | 1949.93, 1972.61, 1981.12, 1982.51, 1983.80, 1988.37, 1996.48, 2013.88, 2026.32, 2028.02, 2128.38 |
| Pi 1.10.0 (Node) | 2328.92 | 2271.74, 2272.05, 2279.45, 2322.58, 2328.08, 2328.92, 2331.16, 2332.39, 2335.02, 2343.48, 2389.06 |
| pi-go `fede632` | 1974.43 | 1925.54, 1930.29, 1956.08, 1970.87, 1973.14, 1974.43, 1976.76, 1982.60, 2022.09, 2031.57, 2106.43 |
| Pi 1.10.0 (Node) | 2332.20 | 2273.72, 2276.81, 2289.46, 2320.38, 2328.48, 2332.20, 2362.41, 2374.32, 2375.80, 2391.29, 2396.55 |
| pi-go `63e9c82` | 1976.81 | 1915.72, 1931.53, 1947.64, 1965.83, 1969.40, 1976.81, 1985.58, 1992.51, 1995.08, 2004.58, 2129.82 |
| Pi 1.10.0 (Node) | 2315.81 | 2282.03, 2282.78, 2304.06, 2313.24, 2313.94, 2315.81, 2317.64, 2323.47, 2368.11, 2378.40, 2386.46 |
| pi-go `a7765fc` | 1970.68 | 1950.71, 1952.20, 1956.48, 1961.59, 1963.83, 1970.68, 1973.44, 1978.96, 1979.76, 1982.33, 2075.22 |
| Pi 1.10.0 (Node) | 2320.23 | 2278.18, 2286.12, 2307.74, 2308.97, 2318.81, 2320.23, 2334.58, 2335.85, 2335.88, 2352.45, 2355.66 |
| pi-go `c4072b7` | 1963.18 | 1863.48, 1896.03, 1913.94, 1957.80, 1959.92, 1963.18, 1964.52, 1967.97, 1976.49, 1992.23, 2079.26 |
| Pi 1.10.0 (Node) | 2322.26 | 2282.59, 2293.38, 2296.65, 2301.83, 2313.47, 2322.26, 2323.23, 2324.20, 2333.83, 2344.08, 2349.17 |
| pi-go `12aceea` | 1965.66 | 1926.97, 1935.92, 1946.01, 1950.50, 1951.36, 1965.66, 1967.91, 1978.23, 1989.60, 2000.58, 2092.28 |
| Pi 1.10.0 (Node) | 2302.26 | 2271.14, 2271.98, 2278.82, 2281.68, 2301.06, 2302.26, 2303.91, 2304.76, 2306.82, 2308.86, 2314.68 |
| pi-go `783f57d` | 1953.63 | 1893.52, 1922.31, 1930.74, 1937.49, 1944.64, 1953.63, 1954.83, 1957.98, 1974.35, 1978.95, 2094.21 |
| Pi 1.10.0 (Node) | 2346.29 | 2306.91, 2319.03, 2336.58, 2338.63, 2345.11, 2346.29, 2353.61, 2357.84, 2360.04, 2375.53, 2395.75 |
| pi-go `9ded9d0` | 1997.73 | 1934.99, 1937.63, 1937.80, 1964.88, 1980.93, 1997.73, 1999.23, 2002.99, 2025.12, 2033.91, 2128.63 |

### Earlier CLI file read runs

Compare clients within each pair. The Go revision, system load and cache state can change between runs.

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 359.56 | 354.17, 354.24, 356.63, 356.84, 357.40, 359.56, 360.47, 361.99, 363.03, 364.67, 365.35 |
| pi-go `d3c9b76` | 40.16 | 38.61, 38.88, 38.98, 39.02, 39.30, 40.16, 40.25, 40.43, 41.04, 41.21, 41.74 |
| Pi 1.10.0 (Node) | 362.01 | 354.05, 354.27, 357.19, 359.83, 361.88, 362.01, 363.35, 368.70, 370.07, 375.78, 376.76 |
| pi-go `38914c9` | 39.67 | 37.40, 37.77, 39.04, 39.21, 39.66, 39.67, 40.50, 41.50, 41.80, 43.64, 79.00 |
| Pi 1.10.0 (Node) | 359.40 | 351.55, 352.25, 353.02, 355.77, 357.32, 359.40, 361.37, 364.24, 366.46, 368.17, 369.51 |
| pi-go `fede632` | 39.75 | 37.77, 38.95, 38.96, 38.97, 38.97, 39.75, 39.80, 40.12, 42.88, 43.23, 46.95 |
| Pi 1.10.0 (Node) | 356.97 | 350.01, 350.08, 350.35, 351.34, 352.80, 356.97, 358.78, 359.06, 361.91, 366.15, 368.92 |
| pi-go `63e9c82` | 39.53 | 37.29, 37.56, 38.95, 39.14, 39.34, 39.53, 39.63, 39.68, 39.85, 39.97, 40.57 |
| Pi 1.10.0 (Node) | 357.98 | 353.01, 354.16, 355.75, 357.19, 357.48, 357.98, 359.13, 359.34, 360.64, 360.64, 361.87 |
| pi-go `a7765fc` | 40.31 | 37.73, 37.78, 38.73, 39.17, 39.50, 40.31, 40.58, 41.47, 41.52, 42.08, 42.25 |
| Pi 1.10.0 (Node) | 354.84 | 351.26, 352.77, 352.95, 353.41, 353.47, 354.84, 356.43, 359.21, 359.93, 360.46, 362.03 |
| pi-go `c4072b7` | 39.86 | 37.01, 38.63, 38.71, 39.40, 39.81, 39.86, 40.49, 40.91, 41.50, 41.80, 47.87 |
| Pi 1.10.0 (Node) | 355.42 | 351.64, 351.68, 352.33, 354.43, 355.16, 355.42, 356.99, 357.94, 358.39, 358.95, 370.08 |
| pi-go `12aceea` | 39.13 | 37.56, 37.74, 38.05, 38.65, 38.96, 39.13, 39.75, 40.21, 40.39, 41.28, 41.37 |
| Pi 1.10.0 (Node) | 353.29 | 348.75, 349.66, 350.02, 350.93, 352.02, 353.29, 354.28, 355.58, 355.76, 356.52, 370.95 |
| pi-go `783f57d` | 38.33 | 37.84, 37.91, 38.02, 38.03, 38.22, 38.33, 38.60, 38.87, 39.00, 39.82, 45.51 |
| Pi 1.10.0 (Node) | 366.58 | 359.31, 364.29, 364.89, 366.47, 366.57, 366.58, 366.81, 369.25, 369.46, 369.94, 370.06 |
| pi-go `9ded9d0` | 39.84 | 38.48, 38.62, 38.80, 39.00, 39.23, 39.84, 40.07, 40.38, 41.07, 42.37, 44.13 |
| Pi 1.10.0 (Node) | 366.37 | 360.97, 362.92, 364.92, 365.94, 366.00, 366.37, 368.64, 369.08, 370.29, 372.22, 377.59 |
| pi-go `7de2f38` | 39.40 | 37.95, 38.80, 38.88, 39.20, 39.25, 39.40, 39.74, 40.02, 40.02, 40.84, 40.87 |

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 387.48 | 371.01, 372.80, 373.62, 382.55, 386.94, 387.48, 389.30, 389.41, 394.27, 415.49, 470.93 |
| pi-go `2627b5e` | 42.64 | 41.15, 41.42, 42.07, 42.40, 42.43, 42.64, 42.85, 43.06, 43.24, 54.33, 64.60 |

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 458.57 | 443.22, 449.03, 451.20, 451.20, 458.00, 458.57, 458.74, 458.88, 459.40, 467.80, 477.81 |
| pi-go `d66187b` | 48.00 | 46.08, 46.76, 46.76, 46.92, 47.64, 48.00, 48.46, 48.65, 49.63, 51.13, 51.64 |

## Ubuntu CLI measurements

These runs used Ubuntu 22.04.3 LTS under WSL on the same x64 machine, with the same Node 22.23.2 and Go 1.26.2 versions. Both runtimes, the Pi 1.10.0 npm installation, the Go executable, the Go build cache and the working fixtures were on the Linux filesystem. The runner came from the shared checkout. The Go executable was built with `-buildvcs=false` from `a3bc13a`. Use the same CLI commands above inside Ubuntu with Linux binaries. The repair fixture runs Bash. Each row contains all 11 sorted measurements in milliseconds after one warm-up.

### File read in Ubuntu

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 257.66 | 246.31, 246.53, 248.91, 252.94, 255.29, 257.66, 258.40, 259.23, 259.68, 259.86, 270.81 |
| pi-go `a3bc13a` | 30.19 | 28.80, 29.48, 29.59, 29.64, 29.75, 30.19, 30.27, 30.39, 30.45, 30.65, 43.35 |

### Project repair in Ubuntu

| CLI | Median | Samples (ms) |
|---|---:|---|
| Pi 1.10.0 (Node) | 507.26 | 499.72, 503.94, 504.14, 504.84, 504.97, 507.26, 513.50, 517.80, 522.84, 524.03, 538.40 |
| pi-go `a3bc13a` | 306.09 | 299.27, 300.97, 303.20, 303.44, 305.16, 306.09, 312.55, 315.68, 319.82, 327.02, 331.66 |

## In-memory operations

The main README uses the run on `7de2f38`. To run the Go commands against that revision, create a separate worktree for `7de2f38` and use it as the working directory. Values below are nanoseconds per operation.

| Scenario | Pi samples | Pi median | Go samples | Go median |
|---|---|---:|---|---:|
| Single in-memory turn | 2505, 2499, 2520 | 2505 | 1342, 1317, 1333 | 1333 |
| Chord immutable replay | 74456, 72731, 75461 | 74456 | 10467, 10727, 11802 | 10727 |
| Search chat catalog | — | — | 39538, 40413, 40040 | 40040 |

### Repeated text reads

```sh
go test -count=5 -benchmem -run '^$' -bench '^BenchmarkRenderedRead$' ./internal/integration/local/tools
```

[BenchmarkRenderedRead](../internal/integration/local/tools/cache_test.go) reads 1,750 lines of 21 bytes each on `849c9f6`. The cached path reopens the file and hashes its content on every iteration. It reuses the rendered result when the content and range match. The uncached path renders the same lines from disk each time. This test excludes the image sniff, JSON parsing, the agent loop, process startup and network requests. Go 1.26.12 ran with 24 logical CPUs on Windows and GOMAXPROCS=8 on Ubuntu under WSL.

| System | Path | All samples (ns/op) | Median (µs/op) | Median bytes/op | Allocs/op |
|---|---|---|---:|---:|---:|
| Windows | Uncached | 175142, 181157, 192673, 207010, 229021 | 192.673 | 210,922 | 22 |
| Windows | Warm cache | 100435, 100788, 101067, 103237, 104963 | 101.067 | 511 | 4 |
| Ubuntu (WSL) | Uncached | 71363, 71697, 72013, 74299, 79041 | 72.013 | 210,497 | 22 |
| Ubuntu (WSL) | Warm cache | 22696, 22804, 22822, 22864, 23119 | 22.822 | 369 | 4 |

The median warm read took 47.5% less time on Windows and 68.3% less on Linux. A one-shot CLI invocation cannot reuse an earlier process's in-memory cache.

### Previous run on `59a4d3c`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 443.83 | 428.94, 438.86, 440.64, 441.33, 442.35, 443.83, 445.14, 445.53, 446.25, 448.60, 449.10 |
| Windows | Read | pi-go | 55.18 | 51.40, 52.26, 53.16, 54.20, 55.01, 55.18, 56.64, 57.16, 58.43, 58.73, 58.73 |
| Windows | Repair | Pi 1.10.0 | 2887.18 | 2825.68, 2827.81, 2831.67, 2836.86, 2867.89, 2887.18, 2900.13, 2903.20, 2932.94, 2984.83, 2999.76 |
| Windows | Repair | pi-go | 2439.42 | 2379.06, 2421.81, 2426.14, 2433.77, 2438.71, 2439.42, 2443.53, 2466.71, 2494.28, 2517.40, 2601.04 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 317.40 | 308.73, 313.00, 313.99, 315.07, 317.26, 317.40, 317.40, 320.11, 320.17, 325.08, 329.52 |
| Ubuntu (WSL) | Read | pi-go | 37.23 | 35.01, 35.43, 36.64, 36.74, 36.89, 37.23, 37.46, 38.98, 39.50, 40.76, 43.54 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 679.89 | 670.18, 673.11, 675.38, 675.99, 679.47, 679.89, 681.79, 687.68, 688.51, 695.35, 700.44 |
| Ubuntu (WSL) | Repair | pi-go | 418.45 | 404.66, 413.05, 414.88, 415.09, 417.85, 418.45, 420.02, 420.11, 424.81, 425.81, 428.02 |

### Previous run on `5da563c`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 389.17 | 382.69, 384.63, 385.90, 386.92, 387.84, 389.17, 392.44, 396.61, 412.59, 421.39, 426.00 |
| Windows | Read | pi-go | 49.20 | 46.79, 46.83, 47.06, 48.26, 48.75, 49.20, 49.56, 52.10, 52.77, 55.54, 65.49 |
| Windows | Repair | Pi 1.10.0 | 2553.07 | 2446.99, 2501.06, 2515.19, 2534.28, 2540.41, 2553.07, 2556.50, 2609.53, 2627.86, 2647.25, 2673.34 |
| Windows | Repair | pi-go | 2180.22 | 2108.20, 2124.56, 2129.84, 2143.03, 2176.26, 2180.22, 2225.31, 2247.37, 2270.16, 2283.01, 2290.34 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 271.98 | 258.27, 261.16, 268.18, 269.56, 270.67, 271.98, 273.32, 275.40, 280.70, 283.67, 314.78 |
| Ubuntu (WSL) | Read | pi-go | 31.35 | 29.71, 30.65, 31.02, 31.20, 31.27, 31.35, 31.44, 31.98, 32.46, 32.81, 34.45 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 586.74 | 555.63, 556.48, 571.60, 584.20, 585.51, 586.74, 588.62, 612.51, 634.72, 638.62, 653.55 |
| Ubuntu (WSL) | Repair | pi-go | 359.31 | 330.24, 330.81, 343.89, 355.56, 358.29, 359.31, 360.80, 362.41, 363.09, 375.09, 392.49 |

### Previous run on `5f51bce`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 369.97 | 361.43, 365.42, 365.45, 365.96, 367.35, 369.97, 371.29, 371.48, 374.10, 378.51, 379.24 |
| Windows | Read | pi-go | 41.83 | 39.95, 41.20, 41.21, 41.45, 41.61, 41.83, 42.36, 42.56, 42.81, 42.89, 43.59 |
| Windows | Repair | Pi 1.10.0 | 2375.46 | 2331.54, 2336.47, 2357.82, 2366.86, 2372.04, 2375.46, 2375.80, 2381.73, 2386.69, 2423.44, 2425.25 |
| Windows | Repair | pi-go | 2017.42 | 1977.12, 2006.67, 2008.02, 2009.06, 2014.04, 2017.42, 2023.09, 2030.97, 2040.77, 2062.52, 2090.27 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 254.64 | 252.88, 253.02, 253.53, 253.87, 254.34, 254.64, 254.93, 255.73, 256.65, 262.64, 265.21 |
| Ubuntu (WSL) | Read | pi-go | 31.46 | 30.95, 31.17, 31.30, 31.33, 31.38, 31.46, 31.72, 32.58, 32.63, 32.81, 32.96 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 524.70 | 520.56, 521.55, 524.03, 524.22, 524.62, 524.70, 524.80, 525.76, 528.38, 530.44, 532.27 |
| Ubuntu (WSL) | Repair | pi-go | 320.81 | 317.40, 317.99, 318.13, 318.75, 319.90, 320.81, 321.09, 321.77, 324.62, 325.03, 328.26 |

### Previous run on `29b8f0e`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 438.86 | 426.28, 430.73, 431.60, 432.39, 434.19, 438.86, 444.11, 446.74, 458.10, 460.91, 461.70 |
| Windows | Read | pi-go | 51.84 | 48.89, 49.45, 50.25, 51.40, 51.51, 51.84, 52.17, 52.28, 52.52, 52.63, 52.82 |
| Windows | Repair | Pi 1.10.0 | 2849.59 | 2791.20, 2800.91, 2818.11, 2826.61, 2846.20, 2849.59, 2854.81, 2862.38, 2920.33, 2929.87, 2986.48 |
| Windows | Repair | pi-go | 2456.58 | 2390.06, 2405.58, 2410.95, 2412.11, 2438.70, 2456.58, 2461.60, 2472.70, 2481.03, 2564.22, 2574.42 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 310.71 | 293.28, 299.61, 301.74, 303.97, 307.04, 310.71, 310.88, 310.99, 311.54, 315.40, 320.93 |
| Ubuntu (WSL) | Read | pi-go | 36.91 | 36.05, 36.15, 36.33, 36.57, 36.84, 36.91, 37.11, 37.41, 37.50, 38.52, 39.21 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 659.94 | 641.56, 644.95, 647.44, 649.76, 652.39, 659.94, 660.02, 664.43, 664.89, 668.71, 674.68 |
| Ubuntu (WSL) | Repair | pi-go | 400.18 | 395.77, 396.31, 398.26, 398.30, 398.32, 400.18, 402.34, 408.50, 408.67, 414.00, 414.37 |

### Previous run on `c77073c`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 444.86 | 399.09, 430.97, 433.62, 435.51, 435.86, 444.86, 447.52, 452.18, 456.37, 458.36, 460.47 |
| Windows | Read | pi-go | 51.01 | 48.51, 49.32, 50.05, 50.33, 50.39, 51.01, 51.40, 51.86, 52.58, 52.95, 53.65 |
| Windows | Repair | Pi 1.10.0 | 2917.44 | 2787.90, 2802.93, 2879.01, 2883.71, 2885.29, 2917.44, 2922.71, 2922.85, 2925.20, 2930.94, 2962.82 |
| Windows | Repair | pi-go | 2495.95 | 2398.90, 2415.11, 2464.19, 2484.42, 2489.83, 2495.95, 2496.63, 2499.76, 2500.11, 2536.56, 2594.49 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 305.81 | 297.65, 298.64, 302.84, 304.01, 305.57, 305.81, 306.64, 306.91, 308.01, 309.73, 310.50 |
| Ubuntu (WSL) | Read | pi-go | 36.51 | 34.72, 35.34, 35.56, 35.73, 35.79, 36.51, 36.89, 37.73, 37.88, 37.89, 38.68 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 643.04 | 622.68, 627.14, 637.97, 640.56, 641.75, 643.04, 644.01, 644.76, 645.57, 649.45, 655.07 |
| Ubuntu (WSL) | Repair | pi-go | 391.71 | 382.17, 386.10, 386.40, 386.68, 390.55, 391.71, 395.31, 396.55, 401.73, 402.19, 402.88 |

### Previous run on `ee4653f`

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 454.02 | 432.31, 440.65, 443.82, 450.17, 451.18, 454.02, 455.70, 456.03, 463.25, 465.85, 468.38 |
| Windows | Read | pi-go | 52.45 | 50.74, 51.17, 51.69, 52.31, 52.34, 52.45, 52.60, 53.10, 54.17, 55.28, 57.68 |
| Windows | Repair | Pi 1.10.0 | 2796.24 | 2693.33, 2711.28, 2776.77, 2779.75, 2794.32, 2796.24, 2798.64, 2802.56, 2803.42, 2803.80, 2907.09 |
| Windows | Repair | pi-go | 2381.42 | 2343.99, 2347.76, 2371.60, 2371.75, 2373.66, 2381.42, 2388.85, 2401.10, 2446.86, 2553.57, 2592.29 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 309.45 | 306.99, 307.13, 308.03, 308.70, 308.99, 309.45, 310.25, 312.82, 313.01, 314.04, 314.06 |
| Ubuntu (WSL) | Read | pi-go | 36.44 | 35.94, 35.95, 36.10, 36.24, 36.39, 36.44, 37.20, 37.47, 37.86, 38.08, 38.43 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 647.58 | 630.59, 636.56, 642.10, 643.32, 646.34, 647.58, 647.95, 649.10, 649.42, 653.31, 656.88 |
| Ubuntu (WSL) | Repair | pi-go | 397.39 | 374.86, 390.26, 390.38, 390.92, 396.66, 397.39, 398.06, 398.10, 398.24, 402.03, 407.86 |

### Previous run on `0b0452d`

Both CLIs took longer in the `ee4653f` run than in this earlier run. Use the paired Pi and Go medians from the same run to compare implementations. These measurements do not isolate the effect of changes between Go revisions.

| System | Task | CLI | Median (ms) | All samples (ms) |
|---|---|---|---:|---|
| Windows | Read | Pi 1.10.0 | 361.25 | 356.84, 357.45, 357.78, 360.24, 360.51, 361.25, 361.53, 362.65, 363.39, 370.23, 371.32 |
| Windows | Read | pi-go | 40.43 | 39.24, 39.25, 39.30, 39.40, 40.19, 40.43, 41.01, 41.04, 41.07, 44.04, 44.36 |
| Windows | Repair | Pi 1.10.0 | 2312.67 | 2284.31, 2288.48, 2295.12, 2306.96, 2310.92, 2312.67, 2324.71, 2325.12, 2341.03, 2363.48, 2377.65 |
| Windows | Repair | pi-go | 1973.03 | 1929.33, 1958.42, 1963.59, 1966.55, 1968.80, 1973.03, 1999.76, 2007.93, 2016.82, 2024.95, 2099.15 |
| Ubuntu (WSL) | Read | Pi 1.10.0 | 247.52 | 243.48, 244.34, 245.30, 245.42, 245.83, 247.52, 247.78, 247.87, 250.07, 250.50, 254.21 |
| Ubuntu (WSL) | Read | pi-go | 29.76 | 28.49, 28.81, 29.51, 29.60, 29.60, 29.76, 29.80, 29.89, 29.94, 30.06, 30.14 |
| Ubuntu (WSL) | Repair | Pi 1.10.0 | 508.37 | 499.74, 502.23, 502.39, 504.77, 505.20, 508.37, 511.32, 512.91, 515.68, 517.30, 531.40 |
| Ubuntu (WSL) | Repair | pi-go | 306.95 | 299.24, 303.17, 304.65, 306.01, 306.80, 306.95, 307.62, 310.40, 311.61, 312.82, 314.40 |

### Previous run on `2627b5e`

| Scenario | Pi samples | Pi median | Go samples | Go median |
|---|---|---:|---|---:|
| Single in-memory turn | 2574, 2486, 2606 | 2574 | 1302, 1447, 1476 | 1447 |
| Chord immutable replay | 72405, 70800, 73507 | 72405 | 10753, 11709, 11558 | 11558 |
| Search chat catalog | — | — | 39128, 38548, 37718 | 38548 |
| Stream snapshots | — | — | 739772, 829030, 887287 | 829030 |
| Session history | — | — | 222342, 226245, 204244 | 222342 |

### Earlier Go revisions

Windows amd64, Ryzen 9 7900X, Go 1.26.2, Node 22.23.2. Medians of three timed samples after warm-up. The Go baseline uses `a225927` plus the benchmark files. The optimized run uses `d57ef07`. Rerun on the same machine before drawing conclusions about changes.

| Operation | Original | Go baseline | Go optimized |
|---|---:|---:|---:|
| Single in-memory turn | 3.24 µs | 1.40 µs | 1.87 µs |
| Chord immutable replay | 71.78 µs | 2,000.24 µs | 16.06 µs |
| Search chat catalog | — | 346.89 µs | 71.59 µs |

- AgentTurn creates one fresh conversation, sends `ping`, uses a scripted completion and checks for `pong`. Each implementation uses its own event and storage interfaces. There is no tool execution, HTTP, inference or disk access. The agent loop was unchanged between Go runs. The timing spread illustrates the noise in these short tests.
- The separate `wait5ms` scenario inserts a nominal five-millisecond timer. Observed medians were 15.44 ms in Node and 5.27 ms in Go. This measures OS timer behavior too. It cannot predict remote model latency.
- Replay appends 256 four-character fragments to one nested 64 KiB ASCII string and checks both lengths. The original uses `applyImmutable` from the pinned checkout. Go bytes allocated per replay fell from about 19,061,000 to 75,568. Other operation mixes can behave differently.
- Catalog search uses `google gemini flash` over the same bundled catalog in both Go runs. This comparison covers the Go implementation only.

## Model selection

Run `go test -run '^$' -bench '^BenchmarkModelScope$' -benchmem -count=5 -benchtime=500ms ./internal/config`. The earlier revision is `2d07999` with `scope_bench_test.go` copied in. The optimized revision was `d7c283b`. Both runs use eight patterns over the pinned catalog with fixture credentials, return 679 models and warm up once before timing. The measured operation includes provider filtering, pattern matching, deduplication and selection of the initial model. It excludes loading a profile from disk.

| Windows amd64 | Samples (ms) | Median | Bytes allocated per operation (median) |
|---|---|---:|---:|
| Earlier Go | 11.878, 12.164, 12.827, 13.002, 11.938 | 12.164 ms | 10,651,014 |
| Optimized Go | 0.567, 0.554, 0.582, 0.585, 0.569 | 0.569 ms | 238,718 |

The change avoids cloning provider-specific maps and pricing data for each model, reuses normalized model names and checks provider availability outside the pattern loop. The 21.4× ratio applies to this operation within pi-go.

## Streaming Markdown

A 12-frame response starts with 48 lines of Go code, then adds a sentence fragment per frame. The first frame always colors all tokens. Later frames can reuse the unchanged block from the previous frame. Both paths use the same Go parser and renderer. The test excludes provider time, terminal I/O and line wrapping.

Run `go test ./internal/ui/tui -run '^$' -bench '^BenchmarkReplyFrames$' -benchmem -count=5 -benchtime=350ms`. On Windows amd64 with Go 1.26.12 and a Ryzen 9 7900X, the median fell from 9.934 ms to 0.990 ms per 12 frames. Changing the code on every frame removes this reuse opportunity.

| Renderer | Five runs in µs per 12 frames | Median allocated bytes |
|---|---|---:|
| Recompute every block | 9948.652, 9934.457, 9938.071, 9895.979, 9932.379 | 756,655 |
| Reuse unchanged blocks | 972.700, 990.238, 987.473, 1031.443, 1016.469 | 319,213 |

`TestWritePrefixAgainstPi` checks [Pi AI's streaming parser](write-stream.mjs) after every Unicode character of four write calls. With `PI_TEST_PI_NPM` set, run `go test -count=1 -v ./internal/ui/tui -run TestWritePrefixAgainstPi`. Paths and contents matched in 264 partial snapshots. This checks argument previews, independent of syntax colors and terminal emulation.

## Full-screen streaming

Run `go test -timeout 240s -run '^$' -bench '^BenchmarkTerminalStream$' -benchmem -count=5 -benchtime=500ms ./internal/ui/tui`. Compare `74f787e` with `8caf4a4` plus the same test file. Each iteration creates a 100 × 30 screen, sends a prompt to a scripted Go model, processes 1,024 immediately available 16-byte fragments and renders the final view. The test checks the whole transcript and a visible portion of the reply. It includes the agent loop and Go viewport layout, excluding network, model latency and output to a physical terminal.

| 16 KiB reply | Earlier Go samples (ms) | Optimized Go samples (ms) | Median ratio |
|---|---|---|---:|
| 1,024 short lines | 555.443, 572.698, 572.272, 562.908, 566.209 | 1.643, 2.421, 2.291, 2.517, 2.341 | 242× |
| One unbroken line | 21,107.361, 21,312.593, 21,476.889, 20,909.593, 21,298.068 | 2.196, 2.276, 2.352, 2.488, 2.616 | 9,057× |

Median cumulative bytes allocated per turn fell from 19,316,328 to 950,312 for short lines and from 1,926,219,928 to 885,541 for the unbroken line. The old viewport repeatedly sliced the growing line for each visible row on every fragment. Now the terminal groups deltas for up to one frame (about 17 ms), flushes before the next control event and lays out each line in one pass. Search still uses the original text. The agent event stream, extension callbacks and RPC clients keep their original update granularity.

These are burst tests of two Go implementations. A slowly streaming provider can deliver each fragment in a separate frame, and the long-line case deliberately stresses the previous worst case. Neither ratio estimates a speedup over the TypeScript application.

## Session selection

```sh
go test -run '^$' -bench '^BenchmarkSelection$' -benchmem -count=5 ./internal/repository/session
```

On Windows amd64 with Go 1.26.2 and a Ryzen 9 7900X, the median of five runs fell from 1,091,204 to 30,758 ns per lookup (35.48×). Allocations fell from 19 to zero, saving 5.04 MB per lookup. The baseline uses `780f239` with the benchmark adapted to its three return values. The test puts a model change at the end and a thinking level at the beginning of a 10,000-entry branch, forcing a full scan. This measures a lookup in a loaded session, excluding disk I/O, parsing and model requests.

## Session list

Run `go test -run '^$' -bench '^BenchmarkSessionList$' -benchmem -count=5 -benchtime=500ms ./internal/repository/session`. Compare `3041c03` plus `list_bench_test.go` with `55db7eb`. Each iteration reads a temporary v3 log from disk, validates the parent chain and builds a searchable index for 2,048 messages with 1 KiB of text each. The benchmark verifies message count and text length. It excludes fixture creation, search and rendering.

| Windows amd64 | Samples (ms) | Median | Bytes allocated per operation (median) |
|---|---|---:|---:|
| Full session replay | 35.714, 38.705, 38.811, 37.207, 37.166 | 37.207 ms | 30,826,182 |
| Streaming index | 34.529, 34.687, 33.714, 34.489, 34.052 | 34.489 ms | 10,457,503 |

The main gain here was 66% fewer bytes allocated. The indexer discards decoded v3 entries after extracting searchable text, and joins the messages once. Legacy logs still need their preceding entries for migration.

## Provider list refresh

Run `go test -run '^$' -bench '^BenchmarkAvailableModels$' -count=5 -benchmem -benchtime=400ms ./internal/service/coding`. The same 41-model fixture ran on Windows amd64, Ryzen 9 7900X, Go 1.26.12. The two builds share the same extension loader. The baseline uses the picker from `6d560ef`. This is a local Go comparison, independent of provider latency.

| Picker | All samples (ns) | Median (ns) | Bytes/op | Allocations/op |
|---|---|---:|---:|---:|
| Before shared catalog enumeration | 69,167 / 64,878 / 60,485 / 67,172 / 60,627 | 64,878 | 88,407 | 488 |
| Shared catalog and preallocated result | 45,578 / 45,689 / 45,057 / 42,220 / 45,240 | 45,240 | 48,334 | 471 |

## Listing available models

Run `go test -run '^$' -bench '^BenchmarkAvailableModels$' -count=5 -benchmem -benchtime=400ms ./internal/service/coding` on `8396a7c`. For the baseline, copy only `internal/app/available_benchmark_test.go` to a worktree at `bcd6c21`. The benchmark constructs the list for one provider with a warm catalog. Each run returns 41 OpenAI chat models with the same initial selection. The benchmark clears other provider credentials in its process. No network request or screen rendering is timed.

| Windows amd64 | Samples (µs) | Median (µs) | Median B/op | Median allocs/op |
|---|---|---:|---:|---:|
| `bcd6c21` | 754.775, 908.638, 774.189, 734.743, 1,035.165 | 774.189 | 2,357,932 | 9,297 |
| `8396a7c` | 42.714, 40.066, 44.608, 42.927, 42.196 | 42.714 | 87,936 | 481 |

Building this list ran **18.12× faster** and allocated **96.27% fewer bytes**. The catalog is sorted by provider. A binary search now locates the requested range before copying the matching chat models. The benefit varies with the number and size of configured providers.

## Streaming JSON updates

Run `go test -run '^$' -bench '^BenchmarkWireStream$' -count=5 -benchmem -benchtime=400ms ./internal/domain/agent` on `ab5bfa4`. For the baseline, copy only `internal/domain/agent/wire_benchmark_test.go` to a worktree at `375637f`. Each iteration encodes 1,024 prebuilt 16-byte text deltas into a counting writer. The final text is 16 KiB. This isolates serialization of `message_update`. It excludes the separate start and end events, model latency, network I/O and terminal rendering.

| Windows amd64 | Samples (ms) | Median (ms) | JSON bytes | Median B/op | Median allocs/op |
|---|---|---:|---:|---:|---:|
| `375637f` | 7.712328, 7.836714, 7.800846, 7.608446, 7.554642 | 7.712 | 17,110,016 | 297,440 | 1,024 |
| `ab5bfa4` | 0.517606, 0.582200, 0.687475, 0.785304, 0.720962 | 0.687 | 267,264 | 246,122 | 1,024 |

Encoding ran **11.22× faster** and produced **98.44% fewer bytes**. Previously, every update repeated the accumulated text in two fields. Each update now carries the current fragment and usage counters. The standalone `message_end` event still delivers the complete answer. The output size depends on fragment size and count.

## Opening the session tree

Run `go test -run '^$' -bench '^BenchmarkOpenTree$' -count=5 -benchmem -benchtime=400ms ./internal/ui/tui` on each revision. The benchmark opens `/tree` on 4,096 in-memory messages without forks, builds the rows, and verifies the row count and selected leaf. File reads and terminal rendering are outside the timer.

| Windows amd64 | Samples (ms) | Median (ms) | Median B/op | Median allocs/op |
|---|---|---:|---:|---:|
| `ac80439` | 6.073978, 6.009248, 6.236233, 5.933740, 5.957285 | 6.009 | 5,940,406 | 49,219 |
| `6477497` | 1.171982, 1.272181, 1.190026, 1.250146, 1.201616 | 1.202 | 524,432 | 4,098 |

The linear case is **5.00× faster** with **91.2% fewer bytes allocated**. It reads the ordered entries directly and formats each row in one buffer. Forked histories still need a tree and use an iterative traversal. Their speedup is unmeasured.

## Sparse file search

Run `go test -run '^$' -bench '^BenchmarkGrepSparse$' -count=5 -benchmem -benchtime=500ms ./internal/integration/local/tools` on `ad0d969`. For the baseline, copy only `internal/integration/local/tools/search_benchmark_test.go` into a worktree at `8d0c35d` and run the same command there. The benchmark opens a warm 5,000,007-byte file with 100,000 ordinary lines followed by one match. It checks the exact file name, line number and output. Directory traversal, Git, model calls and fixture creation are outside the timed interval.

| Windows amd64 | Samples (ms) | Median (ms) | Median B/op | Median allocs/op |
|---|---|---:|---:|---:|
| `8d0c35d` | 7.767593, 8.334658, 7.571778, 7.792251, 7.634218 | 7.768 | 6,476,495 | 100,030 |
| `ad0d969` | 2.338400, 2.563733, 2.398064, 2.335390, 2.309341 | 2.338 | 806 | 10 |

This scan ran **3.32× faster** using a reusable 64 KiB buffer and matching the scanned bytes directly. With zero context lines, unrelated lines need no string copies. The bytes per operation measure new allocations amortized over many iterations. The retained buffer still occupies memory. Dense matches, regular expressions and requests for context lines have different costs.

## Streaming and session projection

Run `make bench` or `go test -run '^$' -bench 'Benchmark(StreamSnapshots|SessionHistory)$' -benchmem -count=3 -benchtime=400ms ./internal/integration/external/llm ./internal/repository/session`. A second local run compared `d3c2205` plus these benchmarks against the buffer and projection changes in `f5d785f`.

| Go operation | Before | After | Allocated before → after |
|---|---:|---:|---:|
| Snapshots from 4,096 text fragments of 16 bytes | 36.79 ms | 1.13 ms | 146.04 MB → 1.93 MB |
| Restore 4,096 in-memory messages | 4.26 ms | 0.23 ms | 8.84 MB → 0.95 MB |

These figures cover the in-memory stages only. Reading JSONL from disk, decoding network events and rendering the terminal take additional time.

The Node benchmark uses the published agent SDK for the loop and the source checkout for Chord. Results are per operation. They do not establish an end-to-end speedup.

## Release recovery

Point `PI_TEST_RELEASE_DIR` at a folder with all six archives and `SHA256SUMS`, set `PI_TEST_RELEASE_TAG` to their tag and run `go test -count=1 -run 'TestRelease|TestRollback' ./internal/integration/local/packages`. The host archive supplies disposable copies for four cases. A partial set rolls back, a missing executable returns, an unexpectedly modified backup blocks all changes, and a complete set stays installed. Each recovery is repeated to check that it is safe to retry. A separate child process exits with the lock held. The next updater can acquire the same lock.

Before v0.4.0, the Windows CLI was also tested without GitHub CLI on PATH. An interrupted upgrade between two locally built versions restored the prior SHA-256 values for both `pi.exe` and `pi-env.exe`. A second check launched the verified `pi.exe.previous` directly with `update --release` after the CLI name went missing. This simulates interrupted file replacement. Physical disk failure was not tested.

## Model profile overrides

With `PI_TEST_PI_NPM` pointing to Pi 1.10.0, run `go test -count=1 -v -run 'Test(ModelOverrides|BuiltinAndExtensionOverrides)' ./internal/config`. The [reference composer](model-overrides.mjs) and Go agreed on eight configured models for names, reasoning flags, thinking levels, compatibility fields, input types, prices and output and context limits. Separate assertions check header isolation, catalog search, immutable defaults and precedence over an extension.

## Reasoning and output budgets

With `PI_TEST_PI_NPM` pointing to the installation of Pi 1.10.0, run `go test -count=1 -v -run TestBudgetAgainstPi ./internal/integration/external/llm`. The [comparison script](thinking-budgets.mjs) loads both the transcript estimator and the provider helpers from Pi AI. It compares input estimates, response ceilings, reasoning caps and Gemini budgets for six effort levels across seven contexts. All 42 rows agreed. Other Go tests inspect the Anthropic, Bedrock, Gemini and OpenAI-compatible request fields and check profile inheritance. No paid inference is involved.

## Pi Roam command channel

Set `PI_TEST_PI_SOURCE` to the pinned Pi checkout and run `go test -count=1 -v -run 'ClientWith|LocalChannel' ./internal/integration/local/roam`. The [fixture](roam-channel.mjs) loads Pi's local socket and Windows pipe code directly, using the failed-start validator from its file store. No plugin process or HTTP service is required. The Go client talked to Pi and Pi's client talked to Go on both Windows and Ubuntu. Repeat with source revisions `b26feb7` and `e96b9ca9` for the legacy P4 and Pi Roam layouts respectively. The fixture selects the protocol from the checkout.

## Chord directory interoperability

Set `PI_TEST_PI_SOURCE` to the pinned Pi checkout and run `go test -count=1 -run TestDirectoryAgainstPi ./internal/usecase/replica` with Node.js 22.23.2 on PATH. The test uses [a Node filesystem adapter](chord-directory.mjs) and imports Pi's `FileSystemSyncRemote` and `remoteHistory` directly. Pi reads a Go snapshot and batch after the original archive slot has been folded, then writes an archive and incremental batch for Go. The test compares 30 history plans covering five starting positions, three sets of snapshots and the presence or absence of an archive. All files are under the temporary test directory. Both directions passed on Windows and Ubuntu under WSL.

The directory test also exchanges per-device bookmarks with Pi's `FileSyncStateStore` in a separate folder. With the same settings, run `go test -count=1 -run TestUploadAgainstPi ./internal/usecase/replica`. The [upload comparison](chord-upload.mjs) calls Pi's `uploadSession` against 14 deterministic outbox and remote combinations. It compares the result, saved bookmark and fingerprint, trim point and uncompressed JSON lines. Both implementations agreed on Windows and Ubuntu under WSL. The standalone Go tests interrupt a real directory upload between remote acceptance and saving the bookmark, retry from two devices, restore the document and check for a rewritten commit.

Run `go test -count=1 -run TestFlushScheduleAgainstPi ./internal/usecase/replica` with the same environment to compare Pi's [scheduler on a virtual clock](chord-scheduler.mjs) with Go's `testing/synctest`. All six schedules matched on Windows and Ubuntu under WSL. An unavailable remote received six attempts over a minute with 600 urgent commits. Separate Go tests cover urgency during an upload and eight concurrent callers waiting for the same final result.

Run `go test -count=1 -run TestBackup ./internal/usecase/replica` to exercise conflict recovery. Two devices write the same session. The test reopens the second device's bookmarks from disk, uploads its next batch to the conflict copy, checks that the original slots did not change and restores the copy. Additional cases cover failure before writing a copy pointer, deletion, a missing or invalid target, a repeated reset and a permanent refusal.

### Radius backup transport

With `PI_TEST_PI_SOURCE` set, run `go test -count=1 -run TestRadiusWire ./internal/integration/external/radius`. A local HTTP server records the same 25 exchanges for Go and [Pi Roam's original RadiusSyncRemote](chord-radius.mjs) on Windows and Ubuntu under WSL. It compares methods, escaped URLs, the protocol header, a rotating test bearer, content types, bodies and decoded results. Cases include malformed input, missing bodies, conflicts, pagination, metadata and deletion. The other Go tests check streaming before EOF, cancellation and credential isolation on redirects. These tests use no live Radius account.

## Session interoperability

Use the Pi 1.10.0 npm installation from the CLI comparison. Set `PI_TEST_PI_NPM` to its absolute root directory, containing `node_modules`. Run the following command from the Go checkout.

```sh
go test -count=1 -v ./internal/repository/session -run '^TestPiSessionInterop$'
```

The unmodified npm `SessionManager` writes a temporary v3 file with 11 entry types. Go checks the selected branch, edits, labels, hidden extension messages, usage and tool results, appends new entries and compacts the session again. Pi checks the retained messages, ordered system sections, tool changes and metadata, then appends another turn that Go reopens. The test uses no external models. Without the environment variable this optional test is skipped.

## Historical performance summary

### In-memory operations on Windows

| Operation | Pi on Node.js | pi-go | Speedup |
|---|---:|---:|---:|
| Run one agent turn with a scripted reply | 2.505 µs | 1.333 µs | 1.88× |
| Apply 256 appends to a 64 KiB string with immutable Chord replay | 74.456 µs | 10.727 µs | 6.94× |

The in-memory tests used three timed samples each, comparing pi-go `7de2f38` with the Pi 1.10.0 SDK and Chord `b26feb7`. [Reproduce the measurements and inspect all samples](README.md).

### Improvements within the Go port

These historical results compare Go revisions around each optimization ([versions and commands](#in-memory-operations)). Allocations are cumulative bytes per operation, excluding memory already held by the input.

| Change | Before | After | Allocated before → after |
|---|---:|---:|---:|
| [Restore the model and thinking level from 10,000 entries](#session-selection) | 1.091 ms | 30.76 µs | 5.04 MB → 0 B |
| Display a 16 KiB burst as 1,024 short lines | 566.21 ms | 2.34 ms | 19.32 MB → 0.95 MB |
| Display the same burst as one unbroken line | 21.30 s | 2.35 ms | 1,926.22 MB → 0.89 MB |
| Buffer 4,096 streamed fragments instead of copying the prefix each time | 36.79 ms | 1.13 ms | 146.04 MB → 1.93 MB |
| [Search a 5 MB log for a single literal match](#sparse-file-search) | 7.77 ms | 2.34 ms | 6.48 MB → 806 B |
| Index a JSONL session with 2,048 messages for `/resume` | 37.21 ms | 34.49 ms | 30.83 MB → 10.46 MB |
| [Encode 1,024 JSON updates for 16 KiB of text](#streaming-json-updates) | 7.71 ms | 0.69 ms | 297 kB → 246 kB |
| [Open the session tree for 4,096 messages](#opening-the-session-tree) | 6.01 ms | 1.20 ms | 5.94 MB → 0.52 MB |
| Follow parent links to restore 4,096 messages in memory | 4.26 ms | 0.23 ms | 8.84 MB → 0.95 MB |
| Combine adjacent appends during immutable replay | 2,000.24 µs | 16.06 µs | 19.06 MB → 75.57 kB |
| [Build the list of 41 available chat models](#listing-available-models) | 774.19 µs | 42.71 µs | 2.36 MB → 87.94 kB |
| Resolve eight model patterns against a warm catalog (679 matches) | 12.16 ms | 0.569 ms | 10.65 MB → 0.239 MB |
| Reuse normalized labels when searching the chat catalog | 346.89 µs | 71.59 µs | — |

For the 16 KiB [JSON stream](#streaming-json-updates), encoding was **11.22× faster** and the updates shrank from 17.11 MB to 267 kB. JSON and RPC clients now read each fragment from `assistantMessageEvent.delta` and the complete answer from `message_end`. Go callbacks still receive partial messages.

The [terminal burst tests](#full-screen-streaming) improved by **242×** for short lines and **9,057×** for one unusually long line. The previous Go viewport reprocessed the entire line for every fragment. The new implementation batches text updates and wraps each line in one pass. These figures describe an extreme case within pi-go. They do not measure performance against the original Pi or time spent waiting for a model.
