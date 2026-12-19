// Compare complete CLI processes against one deterministic loopback provider.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { promisify } from "node:util";

const run = promisify(execFile);
const [modules, binary] = process.argv.slice(2);
assert(modules && binary, "Expected the npm prefix and path to the Go executable");
const cli = resolve(modules, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js");
const clients = [
    { name: "Node", command: process.execPath, args: [cli] },
    { name: "Go", command: resolve(binary), args: [] },
];
const root = await mkdtemp(join(tmpdir(), "pi-bench-"));
const workspace = join(root, "project");
const marker = "verified-content-74152";
const tool = {
    index: 0, id: "call_1", type: "function",
    function: { name: "read", arguments: JSON.stringify({ path: "input.txt" }) },
};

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
        assert.deepEqual(tools.map(t => t.function.name), ["read"]);
        if (++requests === 1) {
            assert.equal(messages.at(-1).role, "user");
        } else {
            assert.equal(requests, 2);
            const result = messages.at(-1);
            assert.equal(result.role, "tool");
            assert.equal(result.tool_call_id, tool.id);
            assert(JSON.stringify(result.content).includes(marker), "read did not return the fixture");
        }
        const first = requests === 1;
        const delta = first ? { tool_calls: [tool] } : { content: "pong" };
        res.writeHead(200, { "Content-Type": "text/event-stream" });
        res.end(chunk({ role: "assistant", ...delta }) +
            chunk({}, first ? "tool_calls" : "stop") + "data: [DONE]\n\n");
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
        "--no-skills", "--no-themes", "--tools", "read", "-p", "Read input.txt"];
    const env = { HOME: root, USERPROFILE: root, NO_PROXY: "127.0.0.1" };
    for (const key of ["PATH", "SystemRoot", "ComSpec", "TEMP", "TMP", "TMPDIR", "PATHEXT"]) {
        if (process.env[key]) env[key] = process.env[key];
    }
    const start = performance.now();
    const child = run(client.command, args, { cwd: workspace, env, timeout: 30000, windowsHide: true });
    child.child.stdin.end();
    const { stdout } = await child;
    const elapsed = performance.now() - start;
    assert.equal(requests, 2);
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
    await writeFile(join(workspace, "input.txt"), marker);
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
    console.log("CLI read, milliseconds per process including startup", process.version);
    for (const { name, times } of clients) {
        times.sort((a, b) => a - b);
        console.log(name, "median", times[5].toFixed(2), "samples", times.map(t => t.toFixed(2)).join(" "));
    }
} finally {
    server.close();
    await rm(root, { recursive: true, force: true });
}
