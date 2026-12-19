// Run from the Go module. See benchmarks/README.md for the pinned dependencies.
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";

const [modules, checkout] = process.argv.slice(2);
const dependency = name => import(pathToFileURL(resolve(modules, "node_modules/@earendil-works", name, "dist/index.js")));
const { runAgentLoop } = await dependency("pi-agent-core");
const { createAssistantMessageEventStream } = await dependency("pi-ai");
const { applyImmutable } = await import(pathToFileURL(resolve(checkout, "packages/chord/src/delta/index.ts")));

const model = { id: "local", api: "openai-completions", provider: "local" };
const config = { model, convertToLlm: messages => messages };
const content = text => [{ type: "text", text }];
async function turn(delay) {
    const prompt = { role: "user", content: content("ping"), timestamp: Date.now() };
    const messages = await runAgentLoop([prompt], { messages: [], tools: [] }, config,
        () => {}, undefined, async () => {
            if (delay) await sleep(delay);
            const stream = createAssistantMessageEventStream();
            const message = { role: "assistant", content: content("pong"), stopReason: "stop",
                api: model.api, provider: model.provider, model: model.id, timestamp: Date.now() };
            stream.push({ type: "done", reason: "stop", message });
            return stream;
        });
    assert.equal(messages.at(-1).content[0].text, "pong");
}

const base = {messages: [{text: "x".repeat(65536)}]};
const batch = Array.from({length: 256}, () => ["a", ["messages", 0, "text"], "abcd"]);
function replay() {
    const value = applyImmutable(base, batch);
    assert.equal(value.messages[0].text.length, 66560);
    assert.equal(base.messages[0].text.length, 65536);
}
async function measure(label, fn) {
    for (let round = 0; round < 4; round++) {
        const start = performance.now();
        let count = 0;
        do {
            const result = fn();
            if (result) await result;
            count++;
        } while (performance.now() - start < 350);
        if (round) console.log(label, Math.round((performance.now() - start) * 1e6 / count), "ns/op");
    }
}
console.log(process.version);
await measure("AgentTurn/local", () => turn(0));
await measure("AgentTurn/wait5ms", () => turn(5));
await measure("Replay", replay);
