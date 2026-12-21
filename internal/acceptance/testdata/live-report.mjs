// Regenerate the checked report without running a model.
import assert from "node:assert/strict";
import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";

const [input, output, batch, fenced] = process.argv.slice(2);
assert(input && Boolean(batch) === Boolean(fenced), "usage: node live-report.mjs MAIN.jsonl [REPORT.md [BATCH.jsonl FENCED.jsonl]]");
const clients = ["Pi 1.10.0", "Go 0.6.1", "Go 0.6.2"];
const models = ["qwen3-0.6b", "qwen3-1.7b"];
const tasks = ["answer", "read", "pair", "repair", "retry"];
const rows = await trials(input, tasks);

async function trials(file, tasks) {
    const rows = (await readFile(file, "utf8")).trim().split(/\r?\n/).map(line => JSON.parse(line));
    const expected = new Set();
    for (const client of clients) for (const model of models) for (const task of tasks)
        for (let rep = 1; rep <= 3; rep++) expected.add([client, model, task, rep].join("/"));
    for (const row of rows) {
        const key = [row.client, row.model, row.task, row.rep].join("/");
        assert(expected.delete(key), "duplicate or unexpected trial: " + key);
        assert(row.e2eMs > 0 && (row.ttftMs === null || row.ttftMs <= row.e2eMs), key);
        assert(row.calls.length > 0 && row.requests >= row.calls.length, key);
        for (const call of row.calls) {
            assert(Number.isInteger(call.input) && Number.isInteger(call.output) && call.predicted === call.output, key);
            assert(call.decodeMs >= 0 && Number.isInteger(call.cached) && call.cached <= call.input, key);
        }
        assert(Number.isInteger(row.matched) && row.matched >= 0 && row.matched <= row.tools.length, key);
        const required = {read: 1, pair: 2, repair: 1, batch: 1, fenced: 1}[row.task] ?? 0;
        assert.equal(row.compared, Math.max(required, row.tools.length), key);
        assert(row.matched <= required && row.matched <= row.tools.filter(t => t.ok).length, key);
        assert.equal(row.passed, row.code === 0 && row.exact && row.matched === row.compared, key);
    }
    assert.equal(expected.size, 0, "missing trials");
    return rows;
}

const sum = (rs, key) => rs.reduce((n, r) => n + r[key], 0);
const format = (n, decimals = 1) => n == null ? "—" : n.toFixed(decimals);
function median(values) {
    const a = values.filter(Number.isFinite).sort((a, b) => a - b);
    if (!a.length) return null;
    return (a[Math.floor((a.length - 1) / 2)] + a[Math.floor(a.length / 2)]) / 2;
}
const count = (rs, key) => rs.filter(r => r[key]).length;
const pct = (n, d) => d ? (100 * n / d).toFixed(1) + "%" : "—";

const caseKey = r => [r.model, r.task, r.rep].join("/");
const paired = new Set([...Map.groupBy(rows, caseKey)]
    .filter(([, trials]) => trials.every(r => r.passed && r.task !== "retry"))
    .map(([key]) => key));

function stats(rs) {
    const calls = rs.flatMap(r => r.calls);
    const tools = rs.flatMap(r => r.tools);
    const retries = rs.filter(r => r.recovered !== null);
    const groups = Map.groupBy(rs, r => r.model + "/" + r.task);
    const perfect = [...groups.values()].filter(g => g.length === 3 && g.every(r => r.passed)).length;
    const intervals = calls.reduce((n, r) => n + Math.max(0, r.predicted - 1), 0);
    const decoding = sum(calls.filter(r => r.predicted > 1), "decodeMs");
    const rss = median(rs.map(r => r.processPeakRssBytes));
    const inputTokens = sum(calls, "input");
    const latency = median(rs.map(r => r.e2eMs));
    const valid = rs.filter(r => r.passed);
    const shared = rs.filter(r => paired.has(caseKey(r)));
    return {
        "Trials": rs.length,
        "Time to first text, median ms": format(median(rs.map(r => r.ttftMs))),
        "Trials with visible text": rs.filter(r => r.ttftMs != null).length,
        "End to end, median ms": format(latency),
        "End to end, p95 ms": format(rs.map(r => r.e2eMs).sort((a,b) => a-b)[Math.ceil(.95 * rs.length) - 1]),
        "Successful runs, median ms": format(median(valid.map(r => r.e2eMs))),
        "Common successes without retries": shared.length,
        "Common successes, median ms": format(median(shared.map(r => r.e2eMs))),
        "Server time per output token, ms": format(intervals ? decoding / intervals : null, 2),
        "Server decode tokens/s": format(decoding ? 1000 * intervals / decoding : null, 2),
        "Tool duration, median ms": format(median(tools.map(t => t.ms)), 3),
        "Model calls / HTTP requests": calls.length + " / " + sum(rs, "requests"),
        "Prompt / output tokens": inputTokens + " / " + sum(calls, "output"),
        "Cached prompt tokens": sum(calls, "cached"),
        "Cached share of input": pct(sum(calls, "cached"), inputTokens),
        "Matched tool calls / positions": sum(rs, "matched") + " / " + sum(rs, "compared"),
        "Tool call accuracy": pct(sum(rs, "matched"), sum(rs, "compared")),
        "Answer contains target text": pct(count(rs, "includesAnswer"), rs.length),
        "Exact answer after trimming": pct(count(rs, "exact"), rs.length),
        "Verified successes / trials": valid.length + " / " + rs.length,
        "Task success rate": pct(valid.length, rs.length),
        "Pass^3": pct(perfect, groups.size),
        "Recovered / injected 503s": count(retries, "recovered") + " / " + retries.length,
        "Recovery rate": pct(count(retries, "recovered"), retries.length),
        "Peak client working set, median MiB": format(rss == null ? null : rss / 1048576),
        "Local provider fee per verified success": valid.length ? "$0" : "—",
        "Total cost per verified success": "Unknown",
    };
}
function pairedDifference(client) {
    const delta = [...Map.groupBy(rows, caseKey)]
        .filter(([key]) => paired.has(key))
        .map(([, trials]) => trials.find(r => r.client === client).e2eMs -
            trials.find(r => r.client === "Go 0.6.2").e2eMs);
    return "| " + client + " | " + delta.filter(d => d > 0).length + "/" + delta.length +
        " | " + format(median(delta)) + " |";
}

const report = ["# Live local inference", "",
    "The [method and limits](README.md#live-local-models) apply to all tables. Each cell uses all attempted runs unless labeled otherwise. A fast incorrect answer is a failed trial.",
    "", "The same two model processes served all three clients. Only the coding agent changed. These local runs incurred no API fees. Hardware and electricity costs were not measured.", ""];
for (const model of [null, ...models]) {
    const subset = rows.filter(r => !model || model === r.model);
    const columns = clients.map(c => stats(subset.filter(r => r.client === c)));
    report.push("## " + (model || "Both models"), "", "| Metric | " + clients.join(" | ") + " |", "|---|---:|---:|---:|");
    for (const field of Object.keys(columns[0])) report.push("| " + field + " | " + columns.map(c => c[field]).join(" | ") + " |");
    report.push("");
}
report.push("## Matched successes", "",
    "Pair the same model, task and repetition. Keep trials all three clients passed and exclude injected failures. A positive delta means Go 0.6.2 finished sooner. The median of differences can differ from the difference of medians.", "",
    "| Reference | Go 0.6.2 faster | Median paired saving, ms |", "|---|---:|---:|",
    pairedDifference(clients[0]), pairedDifference(clients[1]), "");
report.push("## Tasks", "", "Cells show median end-to-end milliseconds and verified successes out of three. The retry case includes the clients’ backoff.", "",
    "| Model | Task | " + clients.join(" | ") + " |", "|---|---|---:|---:|---:|");
for (const model of models) for (const task of tasks) {
    const values = clients.map(client => {
        const sample = rows.filter(r => r.client === client && r.model === model && r.task === task);
        return format(median(sample.map(r => r.e2eMs))) + " ms · " + count(sample, "passed") + "/3";
    });
    report.push("| " + model + " | " + task + " | " + values.join(" | ") + " |");
}
if (batch) {
    report.push("## Code Mode", "",
        "These supplemental trials are excluded from the five-task comparison. Both forms request the same program and exact answer. The inline version puts a period after the script. The fenced version separates the script from the instructions. Each cell shows **exact script executed once / strict passes / attempts**. A strict pass also requires the exact answer and a clean exit.",
        "", "| Prompt | Model | " + clients.join(" | ") + " |", "|---|---|---:|---:|---:|");
    for (const [file, task] of [[batch, "batch"], [fenced, "fenced"]]) {
        const sample = await trials(file, [task]);
        for (const model of models) {
            const values = clients.map(client => {
                const group = sample.filter(r => r.client === client && r.model === model);
                const executed = group.filter(r => r.compared === 1 && r.matched === 1).length;
                return [executed, count(group, "passed"), group.length].join(" / ");
            });
            report.push("| " + (task === "batch" ? "Inline" : "Fenced") + " | " + model + " | " + values.join(" | ") + " |");
        }
    }
    report.push("");
}
const md = report.join("\n") + "\n";
if (output) {
    for (const name of [input, batch, fenced].filter(Boolean)) assert.notEqual(resolve(name), resolve(output));
    await writeFile(output, md);
} else {
    process.stdout.write(md);
}
