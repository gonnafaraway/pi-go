// The v0.6.2 measurements archive includes the pinned clients, model hashes and server options in its README.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { appendFile, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import { performance } from "node:perf_hooks";

const [prefix, oldGo, newGo, output, rounds = "3", filter = ""] = process.argv.slice(2);
assert(output && Number.isInteger(+rounds) && +rounds > 0, "usage: node live.mjs NPM_PREFIX GO_061 GO_062 OUTPUT [ROUNDS] [CASE]");
const clients = [
    ["Pi 1.10.0", process.execPath, resolve(prefix, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js")],
    ["Go 0.6.1", resolve(oldGo)],
    ["Go 0.6.2", resolve(newGo)],
];
const models = [["qwen3-0.6b", 19161], ["qwen3-1.7b", 19162]];

const tasks = [
    { id: "answer", prompt: "Reply with only this exact text: blue green red yellow white black", answer: "blue green red yellow white black" },
    { id: "read", paths: ["input.txt"], prompt: "Use read to open input.txt. Return only the exact code from the file.", answer: "CEDAR-731" },
    { id: "pair", paths: ["left.txt", "right.txt"], prompt: "Use read twice, first on left.txt and then on right.txt. Read both files. Return their contents in that order with one space between them and nothing else.", answer: "LIME-19 PINE-84" },
    { id: "repair", paths: ["sum.go"], prompt: "Read sum.go with the read tool. The test sum(4,3) == 7 fails. Reply with only the corrected Go return statement, without explanation or Markdown.", answer: "return a + b" },
    { id: "retry", retry: true, prompt: "Reply with just the word READY", answer: "READY" },
];
// Kept separate from the common workload because batch() is version specific.
const batchSource = "return (await batch([{id:'a',name:'read',args:{path:'left.txt'}},{id:'b',name:'read',args:{path:'right.txt'},after:['a']}])).join(' ')";
const batch = filter === "batch" || filter === "fenced";
if (batch) tasks.push({
    id: filter,
    prompt: filter === "batch"
        ? "Call codemode once with this exact JavaScript code: " + batchSource + ". Return only the two codes, separated by a space."
        : "Call codemode once with this exact JavaScript code. Return only the two codes, separated by a space.\n\n```js\n" + batchSource + "\n```",
    answer: "LIME-19 PINE-84",
});
const now = () => performance.now();
const round = value => value == null ? null : +value.toFixed(3);

// Keep the sampler alive across runs. Windows PeakWorkingSet64 is a process
// high-water mark, including Node for the upstream CLI, excluding the model.
async function monitor() {
    if (process.platform !== "win32") return { sample: async () => null, close() {} };
    const source = `
    [Console]::WriteLine("ready")
    while (($line = [Console]::ReadLine()) -ne $null) {
        $peak = 0
        try {
            $p = [Diagnostics.Process]::GetProcessById([int]$line)
            do {
                $p.Refresh()
                $peak = [Math]::Max([long]$peak, $p.PeakWorkingSet64)
            } while (!$p.WaitForExit(5))
            $p.Dispose()
        } catch {}
        [Console]::WriteLine($peak)
    }`;
    const ps = spawn("pwsh", ["-NoProfile", "-NonInteractive", "-Command", source], { windowsHide: true });
    const lines = createInterface({ input: ps.stdout })[Symbol.asyncIterator]();
    assert.equal((await lines.next()).value, "ready");
    return {
        async sample(pid) {
            ps.stdin.write(pid + "\n");
            return Number((await lines.next()).value) || null;
        },
        close() { ps.stdin.end(); },
    };
}

async function serve(req, res, trial) {
    assert.equal(req.method, "POST");
    assert.equal(req.url, "/v1/chat/completions");
    let raw = "";
    for await (const chunk of req) raw += chunk;
    const body = JSON.parse(raw);
    assert.equal(body.model, trial.model);
    assert.equal(body.stream, true);
    if (trial.batch) {
        const names = body.tools?.map(t => t.function?.name) ?? [];
        assert(names.includes("codemode") && names.includes("read"), "missing batch tools " + names);
    }
    trial.requests++;
    if (trial.retry && trial.requests === 1) {
        res.writeHead(503, { "content-type": "application/json", "retry-after": "1" });
        res.end(JSON.stringify({ error: { message: "temporary service unavailable", type: "server_error" } }));
        return;
    }
    if (trial.calls.length >= 5) {
        res.writeHead(400, { "content-type": "application/json" });
        res.end(JSON.stringify({ error: { message: "benchmark call budget reached" } }));
        return;
    }
    const call = {};
    trial.calls.push(call);
    // Keep prompts, message history, schemas, tool choices and streamed output intact.
    Object.assign(body, { temperature: 0, seed: 42, max_tokens: 144, stream_options: { include_usage: true } });
    delete body.max_completion_tokens;
    const response = await fetch(trial.base + req.url, {
        method: "POST", headers: { "content-type": "application/json" },
        body: JSON.stringify(body), signal: AbortSignal.timeout(60000),
    });
    if (!response.ok) throw new Error("llama-server HTTP " + response.status);
    res.writeHead(200, { "content-type": "text/event-stream" });
    let pending = "";
    for await (const chunk of response.body.pipeThrough(new TextDecoderStream())) {
        res.write(chunk);
        pending += chunk;
        const lines = pending.split("\n");
        pending = lines.pop();
        for (const line of lines) {
            if (!line.startsWith("data: ") || line.startsWith("data: [DONE]")) continue;
            const event = JSON.parse(line.slice(6));
            if (event.usage) {
                call.input = event.usage.prompt_tokens;
                call.output = event.usage.completion_tokens;
                call.cached = event.usage.prompt_tokens_details?.cached_tokens ?? null;
            }
            if (event.timings) {
                call.decodeMs = event.timings.predicted_ms;
                call.predicted = event.timings.predicted_n;
            }
        }
    }
    res.end();
}

function eventReader(stream, trial) {
    const starts = new Map();
    const lines = createInterface({ input: stream });
    lines.on("line", line => {
        if (!line.trim()) return;
        const event = JSON.parse(line);
        const t = now() - trial.start;
        if (event.type === "message_update" && event.assistantMessageEvent?.type === "text_delta" &&
            event.assistantMessageEvent.delta) trial.ttft ??= t;
        if (event.type === "message_end" && event.message?.role === "assistant") {
            trial.answer = event.message.content.filter(block => block.type === "text").map(b => b.text).join("").trim();
        }
        if (event.type === "tool_execution_start") {
            const tool = { name: event.toolName, path: event.args?.path, batch: event.args?.code === batchSource, start: t };
            trial.tools.push(tool);
            starts.set(event.toolCallId, tool);
        }
        if (event.type === "tool_execution_end") {
            const tool = starts.get(event.toolCallId);
            assert(tool, "tool end without matching start");
            tool.ms = round(t - tool.start);
            tool.ok = !event.isError;
        }
    });
}

async function run(client, model, port, task, rep, sampler, root) {
    const [label, command, ...initial] = client;
    const base = "http://127.0.0.1:" + port;
    const erased = await fetch(base + "/slots/0?action=erase", { method: "POST" });
    assert(erased.ok, "start llama-server with --slot-save-path and one slot");
    await erased.json();
    const trial = { model, base, retry: task.retry, batch, calls: [], tools: [], requests: 0 };
    const dir = join(root, "project");
    await mkdir(dir);
    const server = createServer((req, res) => serve(req, res, trial).catch(error => {
        trial.error = error.message;
        res.destroy();
    }));
    try {
        server.listen(0, "127.0.0.1");
        await once(server, "listening");
        const profile = join(dir, "agent");
        await mkdir(profile);
        const provider = {
            api: "openai-completions", apiKey: "loopback", baseUrl: "http://127.0.0.1:" + server.address().port + "/v1",
            models: [{ id: model, name: model, contextWindow: 8192, maxTokens: 144 }],
        };
        await writeFile(join(profile, "models.json"), JSON.stringify({ providers: { bench: provider } }));
        for (const [file, value] of Object.entries({ "input.txt": "CEDAR-731", "left.txt": "LIME-19", "right.txt": "PINE-84", "sum.go": "package demo\nfunc sum(a, b int) int { return a - b }\n" }))
            await writeFile(join(dir, file), value);
        const args = [...initial, "--agent-dir", profile, "--offline", "--provider", "bench", "--model", model,
            "--mode", "json", "--no-session", ...(batch ? [] : ["--no-extensions"]), "--no-skills", "--no-prompt-templates",
            "--no-context-files", "--no-themes", "--no-approve", "--no-mcp",
            "--system-prompt", batch ? "Use the codemode tool as instructed. No markdown." : "Follow the user exactly. If asked to read files, call the read tool. Never invent file contents. After reading, answer with only the requested text.",
            ...(batch ? ["--tools", "read,codemode"] : task.paths ? ["--tools", "read"] : ["--no-tools"]), "-p", task.prompt];
        const env = { HOME: dir, USERPROFILE: dir, NO_PROXY: "127.0.0.1" };
        for (const key of ["PATH", "SystemRoot", "ComSpec", "TEMP", "TMP", "TMPDIR", "PATHEXT", "WINDIR", "SystemDrive"])
            if (process.env[key]) env[key] = process.env[key];
        trial.start = now();
        const child = spawn(command, args, { cwd: dir, env, windowsHide: true, timeout: 90000 });
        const rss = sampler.sample(child.pid);
        child.stdin.end();
        eventReader(child.stdout, trial);
        let errors = "";
        child.stderr.on("data", chunk => { errors += chunk; });
        const [code, signal] = await once(child, "close");
        const elapsed = now() - trial.start;
        assert(!trial.error, trial.error);
        assert(trial.requests > 0, "CLI made no requests: " + errors.slice(-500));
        if (process.env.PI_BENCH_DEBUG) console.error({ label, code, signal, answer: trial.answer, tools: trial.tools, calls: trial.calls, error: errors.slice(-250) });
        const expected = task.paths ?? [];
        const matched = batch
            ? Number(Boolean(trial.tools[0]?.batch && trial.tools[0]?.ok && trial.tools[0].name === "codemode"))
            : trial.tools.filter((tool, i) => tool.ok && tool.name === "read" && expected[i] &&
                typeof tool.path === "string" && resolve(dir, tool.path) === resolve(dir, expected[i])).length;
        const compared = Math.max(trial.tools.length, batch ? 1 : expected.length);
        const exact = trial.answer === task.answer;
        const includesAnswer = trial.answer?.includes(task.answer) ?? false;
        const passed = code === 0 && exact && matched === compared;
        return {
            model, client: label, task: task.id, rep, passed, exact, includesAnswer, code, signal,
            ttftMs: round(trial.ttft), e2eMs: round(elapsed), processPeakRssBytes: await rss,
            requests: trial.requests, calls: trial.calls, matched, compared,
            tools: trial.tools.map(t => ({ name: t.name, ok: t.ok, ms: t.ms })),
            recovered: task.retry ? code === 0 && trial.calls.length > 0 : null,
        };
    } finally {
        server.closeAllConnections();
        server.close();
        await rm(dir, { recursive: true, force: true, maxRetries: 3 });
    }
}

assert(!filter || tasks.some(t => t.id === filter), "unknown case");
await writeFile(output, "", { flag: "wx" });
const sampler = await monitor();
const roots = [];
try {
    for (let rep = 1; rep <= +rounds; rep++) {
        // All clients see the same path per round. Vary it between rounds
        // because the working directory is part of the actual system prompt.
        const root = await mkdtemp(join(tmpdir(), "pi-live-"));
        roots.push(root);
        for (const [model, port] of models) {
            for (const task of tasks) {
                if (filter && filter !== task.id) continue;
                for (let i = 0; i < clients.length; i++) {
                    const client = clients[(i + rep - 1) % clients.length];
                    const row = await run(client, model, port, task, rep, sampler, root);
                    await appendFile(output, JSON.stringify(row) + "\n", "utf8");
                    console.log(model, client[0], task.id, rep, row.passed, row.e2eMs);
                }
            }
        }
    }
} finally {
    sampler.close();
    for (const root of roots) await rm(root, { recursive: true, force: true, maxRetries: 3 });
}
