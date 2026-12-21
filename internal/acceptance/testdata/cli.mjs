// Compare complete CLI processes against one deterministic loopback provider.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { once } from "node:events";
import { copyFile, mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { promisify } from "node:util";

const run = promisify(execFile);
const [modules, binary, requested = "read"] = process.argv.slice(2);
const demo = modules === "--demo";
const scenario = demo ? "repair" : requested;
assert(["read", "repair"].includes(scenario), "Expected read or repair");
assert(demo || (modules && binary), "Expected --demo [binary] or an npm prefix and a Go executable");
const cli = resolve(modules, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js");

const shell = process.platform === "win32" ? "powershell" : "bash";
const marker = "verified-content-74152";
const broken = "package repair\n\nfunc sum(a, b int) int { return a - b }\n";
const fixed = broken.replace("a - b", "a + b");
const test = { name: shell, args: { command: "go test -count=1 -v .", timeout: 60 } };
const repair = scenario === "repair";
const prompt = repair ? "Repair sum" : "Read input.txt";
const answer = demo ? "Fixed sum.go. TestSum passes." : "pong";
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
const executable = binary ? resolve(binary) : join(root, process.platform === "win32" ? "pi.exe" : "pi");
const clients = [{ name: "Go", command: executable, args: [] }];
if (!demo) clients.unshift({ name: "Node", command: process.execPath, args: [cli] });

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
        if (demo && requests) {
            const step = steps[requests - 1];
            if (requests === 1) assert(JSON.stringify(result.content).includes("--- FAIL: TestSum"));
            if (step.name === shell) {
                console.log(requests === 1 ? "FAIL  TestSum (incorrect sum)" : "PASS  TestSum");
            } else {
                console.log(step.name.padEnd(6) + step.args.path);
            }
        }
        const next = calls[requests++];
        const delta = next ? { tool_calls: [next] } : { content: answer };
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
        ...(demo ? ["--session", "repair.jsonl", "--metrics", "run.jsonl", "--task-id", "repair",
            "--verify-command", "go test -count=1 .", "--expected-tools", steps.map(s => s.name).join(",")] : ["--no-session"]), "--no-context-files", "--no-extensions", "--no-prompt-templates",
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
    assert.equal(stdout.trim(), answer);
    if (demo) {
        console.log(stdout.trim());
        await checkExamples(client.command, env);
    }
    return elapsed;
}

// Run the public examples in the same disposable workspace. No user
// profile, installed extension, hosted account or npm installation is used.
async function checkExamples(binary, env) {
    const invoke = async (args, input = "") => {
        const child = run(binary, args, { cwd: workspace, env, timeout: 30000, windowsHide: true });
        child.child.stdin.end(input);
        return (await child).stdout.trim();
    };
    const report = JSON.parse(await readFile(join(workspace, "run.jsonl"), "utf8"));
    assert.equal(report.llmCalls, 5);
    assert.equal(report.verified, true);
    assert.equal(report.toolCalls, 4);
    assert.equal(report.toolLatencyMs.length, 4);
    assert.equal(report.toolErrors, 1);
    assert.equal(report.inputTokens, null);
    assert(report.e2eMs >= report.ttftMs && report.ttftMs > 0);
    const summary = JSON.parse(await invoke(["metrics", "--k", "2", "run.jsonl"]));
    assert.equal(summary.taskSuccessRate, 1);
    assert.equal(summary.passPowerK, null);
    console.log("PASS  metrics: 5 model calls, 4 tools, 1 verified repair");
    const catalog = await invoke(["--offline", "--list-models", "qwen2.5-coder"]);
    assert.deepEqual(catalog.split(/\s+/), ["ollama", "qwen2.5-coder", "openai-completions", "0", "local"]);
    const extension = "examples/extensions/notes.ts";
    await mkdir(join(workspace, "examples/extensions"), { recursive: true });
    await copyFile(new URL("../../../" + extension, import.meta.url), join(workspace, extension));
    const notes = ["--offline", "--provider", "ollama", "-e", "./" + extension, "--session", "review.jsonl", "-p"];
    const note = "Check redirects before merging";
    assert.equal(await invoke([...notes, "/note " + note]), "Note saved");
    assert.equal(await invoke([...notes, "/note"]), note);
    const branch = await invoke(["--offline", "--export", "review.jsonl", "branch.jsonl"]);
    const entries = (await readFile(branch, "utf8")).trim().split(/\r?\n/).map(line => JSON.parse(line));
    assert.equal(entries.find(e => e.customType === "example.session-note")?.data.text, note);
    const html = await invoke(["--offline", "--export", "repair.jsonl", "repair.html"]);
    assert((await readFile(html, "utf8")).includes(answer));
    const rpc = await invoke(["--offline", "--provider", "ollama", "--mode", "rpc", "--no-session"],
        '{"id":"check","type":"get_messages"}\n');
    assert.deepEqual(JSON.parse(rpc), {
        command: "get_messages", data: { messages: [] }, id: "check", success: true, type: "response",
    });
    const replay = await invoke(["--agent-dir", join(root, "Go"), "--offline", "--mode", "rpc", "--session", "repair.jsonl"],
        '{"id":"last","type":"get_last_assistant_text"}\n');
    assert.equal(JSON.parse(replay).data.text, answer);
    console.log("PASS  catalog, notes, JSONL, HTML and RPC");
}

try {
    if (!binary) {
        await run("go", ["build", "-buildvcs=false", "-o", executable, "./cmd/pi"], { windowsHide: true });
    }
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
    if (!demo) {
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
    }
} finally {
    server.close();
    await rm(root, { recursive: true, force: true });
}
