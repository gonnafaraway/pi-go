// Use the original TypeScript RPC client with a local, scripted provider.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, rm } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

// RpcClient starts its CLI with Node. Bridge bytes unmodified to the Go process.
if (process.argv[2] === "--mode") {
    const child = spawn(process.env.PI_TEST_BINARY, process.argv.slice(2), {
        stdio: ["pipe", "pipe", "inherit"],
    });
    process.stdin.pipe(child.stdin);
    child.stdout.pipe(process.stdout);
    child.on("exit", code => process.exit(code ?? 1));
} else {
    await check();
}

async function check() {
    const [source, binary] = process.argv.slice(2);
    assert(source && binary, "Expected a Pi source checkout and the pi-go executable");
    const path = resolve(source, "packages/coding-agent/src/modes/rpc/rpc-client.ts");
    const { RpcClient } = await import(pathToFileURL(path).href);
    const dir = await mkdtemp(join(tmpdir(), "pi-rpc-test-"));
    const chunks = ["hello ", "мир\u2028🌍"];
    let requests = 0;
    const provider = createServer(async (req, res) => {
        for await (const _ of req) { /* drain the request */ }
        if (++requests === 3) {
            provider.emit("waiting");
            return;
        }
        res.writeHead(200, { "content-type": "text/event-stream" });
        for (const content of chunks) {
            res.write("data: " + JSON.stringify({ choices: [{ delta: { content } }] }) + "\n\n");
        }
        res.end("data: [DONE]\n\n");
    });
    provider.listen(0, "127.0.0.1");
    await once(provider, "listening");
    const client = new RpcClient({
        cwd: dir,
        cliPath: fileURLToPath(import.meta.url),
        env: { PI_TEST_BINARY: resolve(binary) },
        provider: "openai",
        model: "gpt-4o",
        args: [
            "--agent-dir", dir, "--session-dir", dir,
            "--base-url", "http://127.0.0.1:" + provider.address().port + "/v1",
            "--api-key", "fixture", "--no-extensions", "--no-mcp",
            "--no-context-files", "--no-approve", "--no-tools",
        ],
    });
    const all = [];
    client.onEvent(event => all.push(event));
    try {
        await client.start();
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
        const ids = all.filter(e => e.type === "entry_appended").map(e => e.entry.id);
        assert.equal(new Set(ids).size, ids.length);
        assert.deepEqual(ids, entries.slice(-ids.length).map(e => e.id));
        const waiting = once(provider, "waiting", { signal: AbortSignal.timeout(5000) });
        const cancelled = client.collectEvents(5000);
        await client.prompt("cancel");
        await waiting;
        await client.steer("first in queue");
        await client.followUp("second in queue");
        assert.deepEqual(await client.clearQueue(), { steering: ["first in queue"], followUp: ["second in queue"] });
        await client.abort();
        const events = await cancelled;
        assert.deepEqual(events.at(-1), { type: "agent_settled", aborted: true });
        const queue = events.filter(e => e.type === "queue_update");
        assert.deepEqual(queue.at(-1), { type: "queue_update", steering: [], followUp: [] });
        assert.equal((await client.getState()).isStreaming, false);
        assert.equal(requests, 3);
        console.log("PASS: two prompts, Unicode deltas, journal, rename, queue, abort and idle state");
    } finally {
        await client.stop();
        provider.closeAllConnections();
        provider.close();
        await rm(dir, { recursive: true, force: true, maxRetries: 3 });
    }
}
