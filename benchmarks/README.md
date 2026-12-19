# Local performance comparison

Run `make bench` at the module root, or run the Go command below. For comparison, point the Node runner at an isolated npm directory and an upstream source checkout. No provider keys or network requests are needed during measurement.

```sh
go test -run '^$' -bench 'Benchmark(AgentTurn|Replay|CatalogSearch)$' -benchmem -benchtime=350ms -count=3 . ./chord/delta ./internal/api/domain/catalog
npm install --prefix ../pi-bench --ignore-scripts --save-exact @earendil-works/pi-agent-core@1.10.0 @earendil-works/pi-ai@1.10.0
git clone https://github.com/earendil-works/pi ../pi-reference
git -C ../pi-reference checkout b26feb748c83e678aecd1945bf9706cde0b2b278
node --experimental-transform-types benchmarks/upstream.mjs ../pi-bench ../pi-reference
```

## Local sample

Windows amd64, Ryzen 9 7900X, Go 1.26.2, Node 22.23.2. Medians of three timed samples after warm-up. Go baseline uses a225927 plus the benchmark files. Rerun on the same machine before drawing conclusions about changes.

| Operation | Original | Go baseline | Go optimized |
|---|---:|---:|---:|
| Single in-memory turn | 3.24 µs | 1.40 µs | 1.87 µs |
| Chord immutable replay | 71.78 µs | 2,000.24 µs | 16.06 µs |
| Search chat catalog | — | 346.89 µs | 71.59 µs |

- AgentTurn creates one fresh conversation, sends `ping`, uses a scripted completion and checks for `pong`. Each implementation uses its own event and storage interfaces. There is no tool execution, HTTP, inference or disk access. The agent loop was unchanged between Go runs. The timing spread illustrates the noise in these short tests.
- The separate `wait5ms` scenario inserts a nominal five-millisecond timer. Observed medians were 15.44 ms in Node and 5.27 ms in Go. This measures OS timer behavior too. It cannot predict remote model latency.
- Replay appends 256 four-character fragments to one nested 64 KiB ASCII string and checks both lengths. The original uses `applyImmutable` from the pinned checkout. Go bytes allocated per replay fell from about 19,061,000 to 75,568. Other operation mixes can behave differently.
- Catalog search uses `google gemini flash` over the same bundled catalog in both Go runs. This comparison covers the Go implementation only.

## Streaming and session projection

Run `make bench` or `go test -run '^$' -bench 'Benchmark(StreamSnapshots|SessionHistory)$' -benchmem -count=3 -benchtime=400ms ./internal/api/integration/external/llm ./internal/api/repository/session`. A second local run compared d3c2205 plus these benchmarks against the buffer and projection changes.

| Go operation | Before | After | Allocated before → after |
|---|---:|---:|---:|
| Snapshots from 4,096 text fragments of 16 bytes | 36.79 ms | 1.13 ms | 146.04 MB → 1.93 MB |
| Restore 4,096 in-memory messages | 4.26 ms | 0.23 ms | 8.84 MB → 0.95 MB |

These figures cover the in-memory stages only. Reading JSONL from disk, decoding network events and rendering the terminal take additional time.

The Node benchmark uses the published agent SDK for the loop and the source checkout for Chord. Results are per operation. They do not establish an end-to-end speedup.
