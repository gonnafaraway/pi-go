// Start and resume the same virtual selection in both implementations.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { promisify } from "node:util";

const [prefix, executable] = process.argv.slice(2);
assert(prefix && executable, "Expected an npm prefix and Go executable");
const run = promisify(execFile);
const cli = resolve(prefix, "node_modules/@earendil-works/pi-coding-agent/dist/bundle/cli.js");
const node = [process.execPath, cli];
const go = [resolve(executable)];
const root = await mkdtemp(join(tmpdir(), "pi-virtual-"));
const extension = join(root, "router.ts");
const env = { HOME: root, USERPROFILE: root, NO_PROXY: "127.0.0.1" };
for (const name of ["PATH", "SystemRoot", "ComSpec", "TEMP", "TMP", "TMPDIR", "PATHEXT"]) {
    if (process.env[name]) env[name] = process.env[name];
}
const requests = [];
const server = createServer(async (req, res) => {
    let raw = "";
    for await (const chunk of req) raw += chunk;
    const { model, messages } = JSON.parse(raw);
    requests.push([model, req.headers.authorization, messages.at(-1).role]);
    const call = { index: 0, type: "function", id: "read1", function: { name: "read", arguments: '{"path":"input.txt"}' } };
    const delta = requests.length === 1 ? { tool_calls: [call] } : { content: "ok" };
    const part = (delta, finish_reason) => "data: " + JSON.stringify({
        id: "chatcmpl-fixture", object: "chat.completion.chunk", model,
        choices: [{ index: 0, delta, finish_reason }],
    }) + "\n\n";
    res.writeHead(200, { "Content-Type": "text/event-stream" });
    res.end(part({ role: "assistant", ...delta }, null) + part({}, delta.tool_calls ? "tool_calls" : "stop") + "data: [DONE]\n\n");
});

try {
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    await writeFile(join(root, "input.txt"), "fixture");
    await writeFile(extension, `export default function(pi) {
        pi.registerVirtualModel({
            provider: "route", id: "auto", name: "Auto",
            async route(request, ctx) {
                const step = request.state?.step ?? 0;
                if (request.reason !== ["user","continuation","user"][step] ||
                    request.previous?.model.id !== [undefined,"fast","deep"][step]) throw Error("wrong route " + step);
                const id = step === 1 ? "deep" : "fast";
                return { model: ctx.modelRegistry.find(id, id), thinkingLevel: "off", state: {step: step + 1} };
            }
        });
    }`);
    const providers = {};
    for (const id of ["fast", "deep"]) {
        providers[id] = {
            api: "openai-completions", apiKey: id + "-key",
            baseUrl: "http://127.0.0.1:" + server.address().port + "/v1",
            models: [{ id, name: id, contextWindow: 64000, maxTokens: 1024 }],
        };
    }
    for (const [label, first, second] of [["Pi to Go", node, go], ["Go to Pi", go, node]]) {
        const profile = join(root, label);
        // Pi migrates top-level agent-dir journals before parsing --session on POSIX.
        // Keep the explicit journal outside the profile in both directions.
        const file = join(root, label + ".jsonl");
        let sessionId;
        await mkdir(profile);
        await writeFile(join(profile, "models.json"), JSON.stringify({ providers }));
        requests.length = 0;
        for (const [turn, [command, ...args]] of [first, second].entries()) {
            args.push("--agent-dir", profile, "--offline", "--session", file, "-e", extension);
            if (!turn) args.push("--model", "route/auto");
            args.push("-p", turn ? "continue" : "read input.txt");
            const proc = run(command, args, { cwd: root, env, timeout: 30000, windowsHide: true });
            proc.child.stdin.end();
            const { stdout } = await proc;
            assert.equal(stdout.trim(), "ok", label);
            const firstLine = (await readFile(file, "utf8")).split("\n", 1)[0];
            const header = JSON.parse(firstLine);
            assert.equal(header.type, "session");
            assert.ok(header.id);
            if (turn === 0) sessionId = header.id;
            else assert.equal(header.id, sessionId, "session replaced during " + label);
        }
        assert.deepEqual(requests, [["fast", "Bearer fast-key", "user"], ["deep", "Bearer deep-key", "tool"],
            ["fast", "Bearer fast-key", "user"]], label);
        const entries = (await readFile(file, "utf8")).trim().split(/\r?\n/).map(line => JSON.parse(line));
        assert.deepEqual(entries.filter(e => e.customType === "pi.virtual-model-state").map(e => e.data.state.step), [1, 2, 3]);
        assert.deepEqual(entries.filter(e => e.type === "model_change").map(e => e.modelId), ["auto"]);
        assert.deepEqual(entries.filter(e => e.message?.role === "assistant").map(e => e.message.model), ["fast", "deep", "fast"]);
        console.log(label + ": restored virtual selection, state, previous answer and tool continuation");
    }
} finally {
    server.close();
    await rm(root, { force: true, recursive: true });
}
