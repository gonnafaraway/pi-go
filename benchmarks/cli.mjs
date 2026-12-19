// Compare complete CLI processes against one deterministic loopback provider.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { promisify } from "node:util";

const run = promisify(execFile);
const [modules, binary, scenario = "read"] = process.argv.slice(2);
assert(["read", "repair"].includes(scenario), "Expected read or repair");
assert(modules && binary, "Expected the npm prefix and path to the Go executable");
const cli = resolve(modules, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js");
const clients = [
    { name: "Node", command: process.execPath, args: [cli] },
    { name: "Go", command: resolve(binary), args: [] },
];
const shell = process.platform === "win32" ? "powershell" : "bash";
const marker = "verified-content-74152";
const broken = "package repair\n\nfunc sum(a, b int) int { return a - b }\n";
const fixed = broken.replace("a - b", "a + b");
const test = { name: shell, args: { command: "go test -count=1 -v .", timeout: 60 } };
const repair = scenario === "repair";
const prompt = repair ? "Repair sum" : "Read input.txt";
const steps = repair ? [
    { ...test, want: "incorrect sum" },
    { name: "read", args: { path: "sum.go" }, want: "return a - b" },
    {
        name: "edit", want: "sum.go",
        args: { path: "sum.go", edits: [{ oldText: "return a - b", newText: "return a + b" }] },
    },
    { ...test, want: "--- PASS: TestSum" },
] : [{ name: "read", args: { path: "input.txt" }, want: marker }];
const available = [...new Set(steps.map(s => s.name))].sort();
const calls = steps.map(({ name, args }, i) => ({
    index: 0, id: "call_" + (i + 1), type: "function",
    function: { name, arguments: JSON.stringify(args) },
}));
const cache = repair ? (await run("go", ["env", "GOCACHE"])).stdout.trim() : "";
const root = await mkdtemp(join(tmpdir(), "pi-bench-"));
const workspace = join(root, "project");

function chunk(delta, reason = null) {
    const choices = [{ index: 0, delta, finish_reason: reason }];
    const event = { id: "chatcmpl-1", object: "chat.completion.chunk", model: "fixture", choices };
    return "data: " + JSON.stringify(event) + "\n\n";
}

let requests;
const server = createServer(async (req, res) => {
    try {
        assert.equal(req.method, "POST");
        assert.equal(req.url, "/v1/chat/completions");
        let body = "";
        for await (const part of req) body += part;
        const { messages, tools, model } = JSON.parse(body);
        assert.equal(model, "fixture");
        assert.deepEqual(tools.map(t => t.function.name).sort(), available);
        assert(requests <= steps.length);
        const result = messages.at(-1);
        if (requests === 0) {
            assert.equal(result.role, "user");
        } else {
            const previous = requests - 1;
            assert.equal(result.role, "tool");
            assert.equal(result.tool_call_id, calls[previous].id);
            const content = JSON.stringify(result.content);
            assert(content.includes(steps[previous].want), "Step " + requests + ": " + content.slice(0, 1000));
        }
        const next = calls[requests++];
        const delta = next ? { tool_calls: [next] } : { content: "pong" };
        res.writeHead(200, { "Content-Type": "text/event-stream" });
        res.end(chunk({ role: "assistant", ...delta }) +
            chunk({}, next ? "tool_calls" : "stop") + "data: [DONE]\n\n");
    } catch (error) {
        console.error(error);
        res.writeHead(400).end("invalid fixture request");
    }
});

async function measure(client) {
    requests = 0;
    const args = [...client.args, "--agent-dir", join(root, client.name),
        "--provider", "bench", "--model", "fixture", "--offline", "--no-approve",
        "--no-session", "--no-context-files", "--no-extensions", "--no-prompt-templates",
        "--no-skills", "--no-themes", "--tools", available.join(","), "-p", prompt];
    const env = { HOME: root, USERPROFILE: root, NO_PROXY: "127.0.0.1" };
    for (const key of ["PATH", "SystemRoot", "ComSpec", "TEMP", "TMP", "TMPDIR", "PATHEXT"]) {
        if (process.env[key]) env[key] = process.env[key];
    }
    if (repair) {
        Object.assign(env, { GOCACHE: cache, GOWORK: "off", GOPROXY: "off", GOTOOLCHAIN: "local" });
        for (const key of ["ProgramFiles", "ProgramFiles(x86)", "WINDIR", "SystemDrive"]) {
            if (process.env[key]) env[key] = process.env[key];
        }
        await writeFile(join(workspace, "sum.go"), broken);
    }
    const start = performance.now();
    const child = run(client.command, args, { cwd: workspace, env, timeout: repair ? 150000 : 30000, windowsHide: true });
    child.child.stdin.end();
    const { stdout } = await child;
    const elapsed = performance.now() - start;
    assert.equal(requests, steps.length + 1);
    if (repair) assert.equal(await readFile(join(workspace, "sum.go"), "utf8"), fixed);
    assert.equal(stdout.trim(), "pong");
    return elapsed;
}

try {
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    const bench = {
        api: "openai-completions", apiKey: "fixture",
        baseUrl: "http://127.0.0.1:" + server.address().port + "/v1",
        models: [{ id: "fixture", name: "Fixture", contextWindow: 16384, maxTokens: 1024 }],
    };
    await mkdir(workspace);
    if (repair) {
        await writeFile(join(workspace, "go.mod"), "module example.org/repair\n\ngo 1.22\n");
        await writeFile(join(workspace, "sum_test.go"),
            'package repair\nimport "testing"\n' +
            'func TestSum(t *testing.T) { if sum(4, 3) != 7 { t.Fatal("incorrect sum") } }\n');
    } else {
        await writeFile(join(workspace, "input.txt"), marker);
    }
    for (const client of clients) {
        const profile = join(root, client.name);
        await mkdir(profile);
        await writeFile(join(profile, "models.json"), JSON.stringify({ providers: { bench } }));
        client.times = [];
        await measure(client);
    }
    for (let i = 0; i < 11; i++) {
        for (const client of i % 2 ? clients.toReversed() : clients) {
            client.times.push(await measure(client));
        }
    }
    console.log("CLI " + scenario + ", milliseconds per process including startup", process.version);
    for (const { name, times } of clients) {
        times.sort((a, b) => a - b);
        console.log(name, "median", times[5].toFixed(2), "samples", times.map(t => t.toFixed(2)).join(" "));
    }
} finally {
    server.close();
    await rm(root, { recursive: true, force: true });
}
