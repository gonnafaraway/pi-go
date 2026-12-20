// Generate compressed fixtures with the original Pi Chord codecs. The source
// loader maps the two workspace packages directly to their TypeScript entries.
import { registerHooks } from "node:module";
import { mkdir, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { strict as assert } from "node:assert";

const root = process.argv[2];
assert(root, "Pass the Pi source checkout");
function file(path) {
    return pathToFileURL(resolve(root, "packages", path)).href;
}
registerHooks({
    resolve(id, context, next) {
        if (id === "@earendil-works/pi-schema") return { url: file("schema/src/index.ts"), shortCircuit: true };
        if (id === "@earendil-works/pi-telemetry") return { url: file("telemetry/src/index.ts"), shortCircuit: true };
        return next(id, context);
    },
});
const { encodeBatch, encodeSnapshot, decodeBatch, decodeSnapshot } = await import(file("chord/src/sync/batch.ts"));
const record = {
    id: 1, owner: "fixture", namespace: "test", kind: "text", history: "latest",
    createdAt: 1, revision: 1, version: 1, fingerprint: "test-schema",
};
const snapshot = [
    { kind: "manifest", format: 1, schema: 1, lastSeq: 1, nextId: 2 },
    { kind: "document.create", record },
    { kind: "document.revision", id: 1, seq: 1, content: { kind: "base", version: 1, value: { text: "Hello" } } },
    { kind: "end", writes: 2 },
];
const batch = [
    { seq: 2, nextId: 2, writes: [{
        kind: "document.change", id: 1, revision: 1,
        content: { kind: "delta", version: 1, ops: [["a", ["text"], ", мир"]] },
    }] },
    { seq: 3, nextId: 2, writes: [{
        kind: "document.change", id: 1, revision: 2,
        content: { kind: "delta", version: 1, ops: [["a", ["text"], "!"]] },
    }] },
];
const dir = resolve("chord/replica/testdata");
await mkdir(dir, { recursive: true });
for (const [name, data, encode, decode] of [
    ["snapshot", snapshot, encodeSnapshot, decodeSnapshot],
    ["batch", batch, encodeBatch, decodeBatch],
]) {
    const body = Buffer.concat(await Array.fromAsync(encode(data)));
    assert.deepEqual(await Array.fromAsync(decode([body])), data);
    await writeFile(resolve(dir, name + ".gz"), body);
}
