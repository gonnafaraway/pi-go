// Use the original TypeScript RPC client with a local, scripted provider.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { appendFileSync } from "node:fs";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createInterface } from "node:readline";
import { setTimeout as delay } from "node:timers/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const toolNames = ["read", "bash", "powershell", "edit", "write", "grep", "find", "ls"];
let originalTools;
let originalResources;
const replaySnapshots = new Map();

// RpcClient starts its CLI with Node. Bridge bytes unmodified to either implementation.
if (process.argv[2] === "--mode") {
    const env = { HOME: process.cwd(), USERPROFILE: process.cwd(), NO_PROXY: "127.0.0.1" };
    for (const k of ["PATH", "SystemRoot", "ComSpec", "TEMP", "TMP", "TMPDIR", "PATHEXT",
        "ProgramFiles", "ProgramFiles(x86)", "WINDIR", "SystemDrive"]) {
        if (process.env[k]) env[k] = process.env[k];
    }
    const args = process.argv.slice(2);
    const original = process.env.PI_TEST_NPM_CLI;
    if (original) args.unshift(original);
    else env.PI_PACKAGE_DIR = fileURLToPath(new URL("../../../", import.meta.url));
    const child = spawn(original ? process.execPath : process.env.PI_TEST_BINARY, args, {
        env, windowsHide: true,
        stdio: ["pipe", "pipe", "inherit"],
    });
    // Record names only. Forward the original request bytes, including IDs.
    createInterface({ input: process.stdin, crlfDelay: Infinity }).on("line", line => {
        appendFileSync("commands.txt", JSON.parse(line).type + "\n");
    });
    process.stdin.pipe(child.stdin);
    child.stdout.pipe(process.stdout);
    // RpcClient.stop signals this bridge. Keep draining the real CLI until
    // it has closed its pipes so its final events cannot hit a broken stdout.
    process.once("SIGTERM", () => {
        process.stdin.unpipe(child.stdin);
        child.stdout.unpipe(process.stdout);
        child.stdout.resume();
        child.stdin.end();
        const force = setTimeout(() => child.kill("SIGKILL"), 750);
        force.unref();
        child.once("exit", () => clearTimeout(force));
    });
    child.once("close", code => process.exit(code ?? 1));
} else {
    const prefix = process.argv[4];
    if (prefix) {
        await check(resolve(prefix, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js"));
    }
    await check("");
}

async function checkReplay(client, dir, npmCLI, baseUrl) {
    const time = Date.UTC(2026, 0, 3);
    const timestamp = new Date(time).toISOString();
    const text = value => ({ type: "text", text: value });
    const usage = {
        input: 20, output: 4, cacheRead: 2, cacheWrite: 1, totalTokens: 27,
        cost: { input: 0.02, output: 0.04, cacheRead: 0, cacheWrite: 0, total: 0.06 },
    };
    const assistant = (stopReason, content) => ({
        role: "assistant", api: "openai-completions", provider: "fixture", model: "chat-a",
        timestamp: time, stopReason, content, usage,
    });
    const hidden = { type: "thinking", thinking: "", thinkingSignature: "opaque", redacted: true };
    const call = { type: "toolCall", id: "read1", name: "read", arguments: { path: "README.md" } };
    const user = { role: "user", content: [text("question")], timestamp: time };
    const visible = assistant("stop", [text("  previous "), text("answer\n")]);
    for (const [label, last, expected] of [
        ["empty", undefined, undefined],
        ["aborted", assistant("aborted", []), "previous answer"],
        ["failed", assistant("error", [hidden]), "previous answer"],
        ["tool", assistant("toolUse", [call]), "previous answer"],
        ["stopped", assistant("stop", [hidden]), undefined],
        ["blank", assistant("stop", [text(" \n")]), undefined],
        ["partial", assistant("aborted", [hidden, text(" part"), text("ial ")]), "partial"],
        ["length", assistant("length", [text("cut")]), "cut"],
    ]) {
        const path = join(dir, label + ".jsonl");
        const header = { type: "session", version: 3, id: "test-" + label, cwd: dir, timestamp };
        const items = [
            { type: "model_change", provider: "fixture", modelId: "chat-a" },
            { type: "thinking_level_change", thinkingLevel: "off" },
            ...(last ? [user, visible, user, last] : []).map(message => ({ type: "message", message })),
        ];
        const id = i => i.toString(16).padStart(8, "0");
        const entries = items.map((item, i) => ({ ...item, timestamp, id: id(i + 1), parentId: i ? id(i) : null }));
        await writeFile(path, [header, ...entries].map(e => JSON.stringify(e) + "\n").join(""));
        assert.deepEqual(await client.switchSession(path), { cancelled: false });
        const snapshot = {
            answer: await client.getLastAssistantText(), messages: await client.getMessages(),
            state: await client.getState(), stats: await client.getSessionStats(),
            forks: await client.getForkMessages(), entries: await client.getEntries(), tree: await client.getTree(),
        };
        for (const data of [snapshot.state, snapshot.stats]) {
            assert.equal(data.sessionFile, path);
            data.sessionFile = label;
        }
        assert.equal(snapshot.state.model.baseUrl, baseUrl);
        snapshot.state.model.baseUrl = "<local provider>";
        assert.equal(snapshot.answer, expected);
        if (!last) {
            // A metadata-only journal gets a fresh selection. Compare the links
            // and contents separately from the wall clock and generated IDs.
            const extra = snapshot.entries.entries.slice(entries.length);
            assert.deepEqual(extra.map(e => e.type), ["model_change", "thinking_level_change"]);
            const ids = new Map(extra.map((e, i) => [e.id, "new-" + i]));
            assert.equal(ids.size, 2);
            for (const [i, entry] of extra.entries()) {
                assert(entry.id && Number.isFinite(Date.parse(entry.timestamp)));
                assert.equal(entry.parentId, i ? extra[i - 1].id : entries.at(-1).id);
            }
            const dates = new Set(extra.map(e => e.timestamp));
            for (const key of ["tree", "entries"]) {
                snapshot[key] = JSON.parse(JSON.stringify(snapshot[key], (key, value) => {
                    if (key === "timestamp" && dates.has(value)) return "<created>";
                    if (["id", "parentId", "leafId"].includes(key) && ids.has(value)) return ids.get(value);
                    return value;
                }));
            }
        }
        if (npmCLI) replaySnapshots.set(label, snapshot);
        else if (replaySnapshots.has(label)) assert.deepEqual(snapshot, replaySnapshots.get(label));
    }
}

async function checkResources(RpcClient, config, source, npmCLI, baseUrl) {
    const base = resolve(source, "packages/coding-agent/examples/extensions/dynamic-resources");
    const client = new RpcClient({ ...config, args: [...config.args, "-e", join(base, "index.ts")] });
    try {
        await client.start();
        const dynamic = (await client.getCommands())
            .filter(c => ["dynamic", "skill:dynamic-resources"].includes(c.name));
        assert.deepEqual(dynamic.map(c => c.name), ["dynamic", "skill:dynamic-resources"]);
        if (npmCLI) originalResources = dynamic;
        if (originalResources) assert.deepEqual(dynamic, originalResources);
        for (const command of dynamic) assert.equal(command.sourceInfo.baseDir, base);
        await checkReplay(client, config.cwd, npmCLI, baseUrl);
    } finally {
        await client.stop();
    }
}

async function checkSkillExpansion(RpcClient, config) {
    const base = join(config.cwd, "review");
    const file = join(base, "SKILL.md");
    const header = "---\nname: review\ndescription: Check a change\n---\n";
    await mkdir(base);
    await writeFile(file, header + "Old body");
    const client = new RpcClient({ ...config, args: [...config.args, "--skill", file] });
    try {
        await client.start();
        assert((await client.getCommands()).some(c => c.name === "skill:review"));
        await writeFile(file, header + "Updated body\n");
        await client.promptAndWait("/skill:review   check $1", undefined, 5000);
        const prompt = (await client.getMessages()).find(m => m.role === "user");
        assert.equal(prompt.content[0].text, '<skill name="review" location="' + file + '">\n'
            + "References are relative to " + base + ".\n\nUpdated body\n</skill>\n\ncheck $1");
    } finally {
        await client.stop();
    }
}

async function checkControls(client) {
    await client.setSteeringMode("all");
    await client.setFollowUpMode("one-at-a-time");
    await client.setAutoCompaction(false);
    await client.setAutoRetry(false);
    await client.abortRetry();
    const state = await client.getState();
    assert.equal(state.steeringMode, "all");
    assert.equal(state.followUpMode, "one-at-a-time");
    assert.equal(state.autoCompactionEnabled, false);
    await client.setAutoRetry(true);
    await client.setAutoCompaction(true);
    assert(Array.isArray(await client.getCommands()));
    const available = await client.getAvailableModels();
    assert(available.some(m => m.id === "chat-a" && m.provider === "fixture"));
    const next = await client.cycleModel();
    assert(next.model.id && next.model.id !== "chat-a");
    assert.equal((await client.getState()).model.id, next.model.id);
    assert.deepEqual(await client.getAvailableThinkingLevels(), ["off"]);
    await client.setThinkingLevel("high");
    assert.equal((await client.getState()).thinkingLevel, "off");
    assert.equal(await client.cycleThinkingLevel(), null);
    assert.equal((await client.setModel("fixture", "chat-a")).id, "chat-a");
    const levels = await client.getAvailableThinkingLevels();
    assert.deepEqual(levels, ["off", "minimal", "low", "medium", "high"]);
    assert(levels.includes("off"));
    await client.setThinkingLevel("off");
    const cycled = await client.cycleThinkingLevel();
    assert.equal(cycled?.level, levels[1]);
    assert.equal((await client.getState()).thinkingLevel, levels[1]);
    await client.setThinkingLevel("off");
}

async function checkSessions(client, events, dir) {
    const original = await client.getState();
    assert.equal(original.sessionName, "RPC test");
    const messages = await client.getMessages();
    assert.equal(original.messageCount, messages.length);
    assert.equal(messages[0].content, "");
    assert.deepEqual(messages.map(m => m.role),
        ["system", "user", "assistant", "user", "assistant", "user", "assistant"]);
    assert.equal(messages.find(m => m.role === "user").content[0].text, "first");
    if (process.env.PI_TEST_RPC_DEBUG) console.error("roles", messages.map(m => [m.role, m.stopReason]), Object.keys(messages[0]));
    const stats = await client.getSessionStats();
    assert.equal(stats.sessionId, original.sessionId);
    assert.equal(stats.assistantMessages, 3);
    assert.equal(messages.at(-1).stopReason, "aborted");
    assert.equal(messages.at(-1).errorMessage, "Request aborted");
    const forks = await client.getForkMessages();
    assert.deepEqual(forks.slice(0, 2).map(m => m.text), ["first", "second"]);
    const { entries, leafId } = await client.getEntries();
    const tree = await client.getTree();
    assert.equal(tree.leafId, leafId);
    assert(tree.tree.length > 0);
    const tail = await client.getEntries(entries.at(-2).id);
    assert.deepEqual(tail.entries.map(e => e.id), [entries.at(-1).id]);
    const exported = await client.exportHtml(join(dir, "session.html"));
    assert.match(await readFile(exported.path, "utf8"), /first/);
    assert.deepEqual(await client.clone(), { cancelled: false });
    assert.notEqual((await client.getState()).sessionId, original.sessionId);
    assert.deepEqual(await client.getMessages(), messages);
    assert.deepEqual(await client.fork(forks[1].entryId), { cancelled: false, text: "second" });
    assert.deepEqual((await client.getForkMessages()).map(m => m.text), ["first"]);
    assert.deepEqual(await client.newSession(original.sessionFile), { cancelled: false });
    assert.equal((await client.getMessages()).length, 0);
    assert.deepEqual((await client.getEntries()).entries.slice(0, 2).map(e => e.type),
        ["model_change", "thinking_level_change"]);
    assert.deepEqual(await client.switchSession(original.sessionFile), { cancelled: false });
    assert.equal((await client.getState()).sessionId, original.sessionId);
    assert.deepEqual(await client.getMessages(), messages);
    const summary = await client.compact("preserve the goal");
    assert.equal(summary.firstKeptEntryId, entries[4].id);
    assert.equal(summary.summary, "No prior history.\n\n---\n\n**Turn Context (split turn):**\n\nhello мир\u2028🌍");
    assert.deepEqual(summary.details, { readFiles: [], modifiedFiles: [] });
    assert.equal(summary.usage.totalTokens, 0);
    const after = await client.getMessages();
    assert.equal(after[0].role, "system");
    assert.equal(after[1].role, "compactionSummary");
    assert.equal(after[1].summary, summary.summary);
    assert.equal(after[1].tokensBefore, summary.tokensBefore);
    assert(after[1].timestamp > 0);
    assert.deepEqual(after.slice(2), messages.slice(2));
    if (process.argv[4]) {
        // Each runtime installs its own system prompt and tool descriptions.
        // Ask Pi's SDK to calculate both counts for the actual journal in use.
        const sdk = resolve(process.argv[4], "node_modules/@earendil-works/pi-coding-agent/dist/core/compaction/compaction.js");
        const { estimateTokens, prepareCompaction } = await import(pathToFileURL(sdk).href);
        const plan = prepareCompaction(entries, { keepRecentTokens: 8 });
        assert.equal(summary.firstKeptEntryId, plan.firstKeptEntryId);
        assert.equal(summary.tokensBefore, plan.tokensBefore);
        assert.equal(summary.estimatedTokensAfter, after.reduce((n, m) => n + estimateTokens(m), 0));
    }
    assert(events.some(e => e.type === "compaction_start" && e.reason === "manual"));
    assert(events.some(e => e.type === "compaction_end" && !e.error));
    assert.equal((await client.getState()).isCompacting, false);
}

async function checkShell(client, dir, events) {
    const result = await client.bash("printf rpc-ok");
    assert.equal(result.exitCode, 0);
    assert.equal(result.output, "rpc-ok");
    const updates = events.filter(e => e.type === "bash_execution_update");
    assert(updates.length > 0 && updates.every(e => e.id && e.id === updates[0].id));
    assert.equal(updates.map(e => e.delta).join(""), "rpc-ok");
    const running = client.bash("printf ready > rpc-started && exec sleep 15");
    try {
        const deadline = Date.now() + 5000;
        while (await readFile(join(dir, "rpc-started"), "utf8").catch(() => "") !== "ready") {
            assert(Date.now() < deadline, "bash did not start");
            await delay(25);
        }
    } finally {
        await client.abortBash();
    }
    assert.equal((await running).cancelled, true);
}

async function check(npmCLI) {
    const [source, binary] = process.argv.slice(2);
    assert(source && binary, "Expected a Pi source checkout and the pi-go executable");
    const path = resolve(source, "packages/coding-agent/src/modes/rpc/rpc-client.ts");
    const { RpcClient } = await import(pathToFileURL(path).href);
    const dir = await mkdtemp(join(tmpdir(), "pi-rpc-test-"));
    const chunks = ["hello ", "мир\u2028🌍"];
    let requests = 0;
    const provider = createServer(async (req, res) => {
        let body = "";
        for await (const part of req) body += part;
        const request = JSON.parse(body);
        if (process.env.PI_TEST_RPC_DEBUG) console.error("http", requests, req.url);
        assert.equal(req.headers.authorization, "Bearer fixture");
        if (requests < 3) {
            assert.deepEqual(request.tools.map(t => t.function.name), toolNames);
            assert.deepEqual(request.tools.map(t => t.function.strict), [true, true, true, true, true, false, false, false]);
            const read = request.tools[0].function.parameters;
            assert.equal(read.additionalProperties, false);
            assert.deepEqual([...read.required].sort(), ["limit", "offset", "path"]);
            assert.deepEqual(read.properties.limit.anyOf.map(v => v.type), ["number", "null"]);
            assert.equal(request.tools[3].function.parameters.properties.edits.items.additionalProperties, false);
            for (const { function: fn } of request.tools) {
                for (const key of ["promptSnippet", "promptGuidelines", "constrainedSampling"]) {
                    assert(!(key in fn), key + " leaked to the provider");
                }
            }
        }
        if (requests === 3) assert.match(JSON.stringify(request.messages), /preserve the goal/);
        if (++requests === 3) {
            provider.emit("waiting");
            return;
        }
        res.writeHead(200, { "content-type": "text/event-stream" });
        for (const content of chunks) {
            res.write("data: " + JSON.stringify({ choices: [{ delta: { content } }] }) + "\n\n");
        }
        res.end('data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}\n\ndata: [DONE]\n\n');
    });
    provider.listen(0, "127.0.0.1");
    await once(provider, "listening");
    const model = id => ({
        id, name: id, reasoning: id === "chat-a", input: ["text"], contextWindow: 65536, maxTokens: 1024,
        compat: { supportsStrictMode: true },
    });
    const fixture = {
        api: "openai-completions",
        apiKey: "fixture",
        baseUrl: "http://127.0.0.1:" + provider.address().port + "/v1",
        models: [model("chat-a"), model("chat-b")],
    };
    await writeFile(join(dir, "models.json"), JSON.stringify({ providers: { fixture } }));
    await writeFile(join(dir, "settings.json"), JSON.stringify({ compaction: { keepRecentTokens: 8 } }));
    const config = {
        cwd: dir,
        cliPath: fileURLToPath(import.meta.url),
        env: { PI_TEST_BINARY: resolve(binary), PI_TEST_NPM_CLI: npmCLI },
        provider: "fixture",
        model: "chat-a",
        args: [
            "--agent-dir", dir, "--session-dir", dir,
            "--no-extensions", "--no-mcp", "-e", fileURLToPath(new URL("../../../examples/extensions/notes.ts", import.meta.url)),
            "--no-context-files", "--no-approve", "--tools", toolNames.join(","), "--offline",
        ],
    };
    const client = new RpcClient(config);
    const all = [];
    client.onEvent(event => {
        if (process.env.PI_TEST_RPC_DEBUG) console.error(event.type, event.message?.errorMessage ?? "");
        all.push(event);
    });
    try {
        await checkResources(RpcClient, config, source, npmCLI, fixture.baseUrl);
        await client.start();
        if (process.env.PI_TEST_RPC_DEBUG) console.error("connected", npmCLI ? "Pi" : "Go", (await client.getState()).model?.id);
        const initial = await client.getEntries();
        assert.deepEqual(initial.entries.map(e => e.type), ["model_change", "thinking_level_change"]);
        assert.equal(initial.entries[0].modelId, "chat-a");
        assert.deepEqual(await client.getMessages(), []);
        for (const prompt of ["first", "second"]) {
            const events = await client.promptAndWait(prompt, undefined, 5000);
            assert.equal(events.at(-2).type, "agent_end");
            assert.deepEqual(events.at(-1), { type: "agent_settled", aborted: false });
            const updates = events.filter(e => e.type === "message_update");
            for (const event of updates) {
                assert(event.usage && !event.message && !event.assistantMessageEvent.partial);
            }
            const text = updates.filter(e => e.assistantMessageEvent.type === "text_delta")
                .map(e => e.assistantMessageEvent.delta).join("");
            assert.equal(text, chunks.join(""));
            assert.equal(await client.getLastAssistantText(), text);
        }
        await client.setSessionName("RPC test");
        assert(all.some(e => e.type === "session_info_changed" && e.name === "RPC test"));
        const { entries } = await client.getEntries();
        assert.equal(entries.filter(e => e.message?.role === "user").length, 2);
        assert.equal(all.filter(e => e.type === "entry_appended").length, 0);
        const system = entries.find(e => e.message?.role === "system")?.message;
        assert.deepEqual(Object.keys(system.sections), ["preamble", "tools", "rules", "docs", "model", "cwd"]);
        assert.equal(system.content, "");
        assert(system.sections.preamble.includes("coding assistant"));
        assert(system.sections.tools.includes("- bash:"));
        assert(system.sections.rules.includes("Be concise"));
        const docs = system.sections.docs;
        assert.match(docs, /^<docs>\nPi documentation \(read only when/);
        const locations = [["Main documentation", "README.md"], ["Examples", "examples"]];
        if (npmCLI) locations.push(["Additional docs", "docs"]);
        for (const [label, suffix] of locations) {
            const line = docs.split("\n").find(row => row.startsWith("- " + label + ": "));
            assert(line && line.replaceAll("\\", "/").includes("/" + suffix), label);
        }
        if (!npmCLI) assert(docs.includes("examples/extensions/notes.ts") && !docs.includes("docs/guide.md"));
        assert.equal(system.sections.model, "<model>\nYou are powered by the model chat-a (provider: fixture).\n</model>");
        assert.match(system.sections.cwd, /^<cwd>\n.+\n<\/cwd>$/);
        assert.equal(entries.filter(e => e.message?.role === "system").length, 1);
        assert.deepEqual(system.toolsAdded.map(t => t.name), toolNames);
        const tools = { schemas: system.toolsAdded, snippets: system.sections.tools, rules: system.sections.rules };
        if (npmCLI) originalTools = tools;
        else if (originalTools) assert.deepEqual(tools, originalTools);
        assert.deepEqual(entries.slice(0, 3).map(e => e.type), ["model_change", "thinking_level_change", "message"]);
        if (process.env.PI_TEST_RPC_DEBUG) {
            console.error("entries", entries.map(e => e.type), "system", JSON.stringify({
                sections: Object.keys(system?.sections ?? {}), tool: Object.keys(system?.toolsAdded?.[0] ?? {}),
                content: typeof system?.content, size: system?.content?.length,
            }));
        }
        const waiting = once(provider, "waiting", { signal: AbortSignal.timeout(5000) });
        const cancelled = client.collectEvents(5000);
        await client.prompt("cancel");
        await waiting;
        const live = await client.getEntries();
        assert.equal(live.entries.at(-1).message.role, "user");
        assert.equal((await client.getTree()).leafId, live.leafId);
        assert.equal((await client.getForkMessages()).at(-1).text, "cancel");
        assert.deepEqual((await client.getEntries(live.leafId)).entries, []);
        await assert.rejects(client.getEntries("not-an-entry"), /Entry not found: not-an-entry/);
        await client.steer("first in queue");
        await client.followUp("second in queue");
        assert.deepEqual(await client.clearQueue(), { steering: ["first in queue"], followUp: ["second in queue"] });
        await client.abort();
        const events = await cancelled;
        assert.deepEqual(events.at(-1), { type: "agent_settled", aborted: true });
        const turn = events.find(e => e.type === "turn_end");
        assert.equal(turn.message.stopReason, "aborted");
        assert.equal(events.at(-2).messages.at(-1).stopReason, "aborted");
        const queue = events.filter(e => e.type === "queue_update");
        assert.deepEqual(queue.at(-1), { type: "queue_update", steering: [], followUp: [] });
        assert.equal((await client.getState()).isStreaming, false);
        assert.equal(requests, 3);
        await checkControls(client);
        await checkSessions(client, all, dir);
        await checkShell(client, dir, all);
        assert.equal(requests, 4);
        assert.equal(all.filter(e => e.type === "entry_appended").length, 0);
        assert((await client.getCommands()).some(command => command.name === "note"));
        const previousMessages = await client.getMessages();
        for (const [command, expected] of [["/note Проверить тесты", "Note saved"], ["/note", "Проверить тесты"]]) {
            const start = all.length;
            await client.prompt(command);
            const notified = () => all.slice(start).some(e => e.type === "extension_ui_request"
                && e.method === "notify" && e.message === expected);
            for (let i = 0; i < 100 && !notified(); i++) await delay(20);
            assert(notified(), "note command missing expected notification");
            for (let i = 0; i < 100 && (await client.getState()).isStreaming; i++) await delay(20);
        }
        assert.equal(requests, 4);
        assert.deepEqual(await client.getMessages(), previousMessages);
        const savedNotes = (await client.getEntries()).entries.filter(e => e.customType === "example.session-note");
        assert.deepEqual(savedNotes.map(e => e.data.text), ["Проверить тесты"]);
        await checkSkillExpansion(RpcClient, config);
        const typesPath = resolve(source, "packages/coding-agent/src/modes/rpc/rpc-types.ts");
        const types = (await readFile(typesPath, "utf8")).replaceAll("\r\n", "\n")
            .split("export type RpcCommand =")[1].split(";\n\n")[0];
        const expected = new Set(Array.from(types.matchAll(/id\?: string; type: "([^"]+)"/g), m => m[1]));
        const observed = new Set((await readFile(join(dir, "commands.txt"), "utf8")).trim().split("\n"));
        assert.equal(expected.size, 33);
        assert.deepEqual(observed, expected);
        console.log((npmCLI ? "Pi" : "Go") + " PASS: all " + expected.size + " RPC command names via the original RpcClient");
    } finally {
        await client.stop();
        provider.closeAllConnections();
        provider.close();
        await rm(dir, { recursive: true, force: true, maxRetries: 3 });
    }
}
