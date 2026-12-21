# Live local inference

The [method and limits](README.md#live-local-models) apply to all tables. Each cell uses all attempted runs unless labeled otherwise. A fast incorrect answer is a failed trial.

The same two model processes served all three clients. Only the coding agent changed. These local runs incurred no API fees. Hardware and electricity costs were not measured.

## Both models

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

## qwen3-0.6b

| Metric | Pi 1.10.0 | Go 0.5.0 | Go 0.6.0 |
|---|---:|---:|---:|
| Trials | 15 | 15 | 15 |
| Time to first text, median ms | 1625.4 | 843.4 | 832.9 |
| Trials with visible text | 15 | 15 | 15 |
| End to end, median ms | 1753.0 | 1249.5 | 1234.6 |
| End to end, p95 ms | 2967.6 | 2287.3 | 2312.9 |
| Successful runs, median ms | 2240.2 | 2235.4 | 2237.0 |
| Common successes without retries | 6 | 6 | 6 |
| Common successes, median ms | 1821.9 | 1279.4 | 1299.9 |
| Server time per output token, ms | 19.17 | 19.09 | 19.08 |
| Server decode tokens/s | 52.18 | 52.39 | 52.42 |
| Tool duration, median ms | 7.107 | 0.781 | 0.722 |
| Model calls / HTTP requests | 21 / 24 | 18 / 21 | 18 / 21 |
| Prompt / output tokens | 6996 / 417 | 5652 / 345 | 5652 / 345 |
| Cached prompt tokens | 2325 | 1182 | 1182 |
| Cached share of input | 33.2% | 20.9% | 20.9% |
| Matched tool calls / positions | 9 / 12 | 6 / 12 | 6 / 12 |
| Tool call accuracy | 75.0% | 50.0% | 50.0% |
| Answer contains target text | 100.0% | 80.0% | 80.0% |
| Exact answer after trimming | 80.0% | 60.0% | 60.0% |
| Verified successes / trials | 12 / 15 | 9 / 15 | 9 / 15 |
| Task success rate | 80.0% | 60.0% | 60.0% |
| Pass^3 | 80.0% | 60.0% | 60.0% |
| Recovered / injected 503s | 3 / 3 | 3 / 3 | 3 / 3 |
| Recovery rate | 100.0% | 100.0% | 100.0% |
| Peak client working set, median MiB | 103.9 | 28.8 | 29.0 |
| Local provider fee per verified success | $0 | $0 | $0 |
| Total cost per verified success | Unknown | Unknown | Unknown |

## qwen3-1.7b

| Metric | Pi 1.10.0 | Go 0.5.0 | Go 0.6.0 |
|---|---:|---:|---:|
| Trials | 15 | 15 | 15 |
| Time to first text, median ms | 3505.1 | 3163.3 | 3154.3 |
| Trials with visible text | 15 | 15 | 15 |
| End to end, median ms | 4549.1 | 4140.2 | 4117.0 |
| End to end, p95 ms | 6704.2 | 6462.0 | 6421.3 |
| Successful runs, median ms | 3097.4 | 2695.8 | 2706.3 |
| Common successes without retries | 6 | 6 | 6 |
| Common successes, median ms | 3973.6 | 3642.6 | 3658.5 |
| Server time per output token, ms | 45.72 | 45.99 | 45.61 |
| Server decode tokens/s | 21.87 | 21.74 | 21.92 |
| Tool duration, median ms | 7.257 | 0.774 | 0.598 |
| Model calls / HTTP requests | 24 / 27 | 24 / 27 | 24 / 27 |
| Prompt / output tokens | 8391 / 543 | 8331 / 531 | 8331 / 531 |
| Cached prompt tokens | 3519 | 3501 | 3501 |
| Cached share of input | 41.9% | 42.0% | 42.0% |
| Matched tool calls / positions | 12 / 12 | 12 / 12 | 12 / 12 |
| Tool call accuracy | 100.0% | 100.0% | 100.0% |
| Answer contains target text | 100.0% | 100.0% | 100.0% |
| Exact answer after trimming | 60.0% | 60.0% | 60.0% |
| Verified successes / trials | 9 / 15 | 9 / 15 | 9 / 15 |
| Task success rate | 60.0% | 60.0% | 60.0% |
| Pass^3 | 60.0% | 60.0% | 60.0% |
| Recovered / injected 503s | 3 / 3 | 3 / 3 | 3 / 3 |
| Recovery rate | 100.0% | 100.0% | 100.0% |
| Peak client working set, median MiB | 103.6 | 29.3 | 29.3 |
| Local provider fee per verified success | $0 | $0 | $0 |
| Total cost per verified success | Unknown | Unknown | Unknown |

## Matched successes

Pair the same model, task and repetition. Keep trials all three clients passed and exclude injected failures. A positive delta means Go 0.6.0 finished sooner. The median of differences can differ from the difference of medians.

| Reference | Go 0.6.0 faster | Median paired saving, ms |
|---|---:|---:|
| Pi 1.10.0 | 12/12 | 333.6 |
| Go 0.5.0 | 7/12 | 7.5 |

## Tasks

Cells show median end-to-end milliseconds and verified successes out of three. The retry case includes the clients’ backoff.

| Model | Task | Pi 1.10.0 | Go 0.5.0 | Go 0.6.0 |
|---|---|---:|---:|---:|
| qwen3-0.6b | answer | 721.9 ms · 3/3 | 408.7 ms · 3/3 | 397.7 ms · 3/3 |
| qwen3-0.6b | read | 1753.0 ms · 3/3 | 1176.9 ms · 0/3 | 1184.5 ms · 0/3 |
| qwen3-0.6b | pair | 2913.0 ms · 3/3 | 2235.4 ms · 3/3 | 2237.0 ms · 3/3 |
| qwen3-0.6b | repair | 1584.9 ms · 0/3 | 1249.5 ms · 0/3 | 1234.6 ms · 0/3 |
| qwen3-0.6b | retry | 2710.9 ms · 3/3 | 2284.7 ms · 3/3 | 2303.2 ms · 3/3 |
| qwen3-1.7b | answer | 1299.3 ms · 3/3 | 987.7 ms · 3/3 | 975.0 ms · 3/3 |
| qwen3-1.7b | read | 4549.1 ms · 0/3 | 4140.2 ms · 0/3 | 4117.0 ms · 0/3 |
| qwen3-1.7b | pair | 6573.9 ms · 3/3 | 6448.8 ms · 3/3 | 6350.3 ms · 3/3 |
| qwen3-1.7b | repair | 4915.9 ms · 0/3 | 4506.4 ms · 0/3 | 4510.5 ms · 0/3 |
| qwen3-1.7b | retry | 3097.4 ms · 3/3 | 2695.8 ms · 3/3 | 2706.3 ms · 3/3 |
