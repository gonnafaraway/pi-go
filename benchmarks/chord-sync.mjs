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
const table = "demo:tasks";
const definition = {
    kind: "table", table, version: 1, state: "ready", fingerprint: "tasks-v1", key: ["owner", "id"],
    columns: {
        owner: { type: "str" }, id: { type: "int" }, title: { type: "str" }, count: { type: "int" },
        ready: { type: "bool" }, note: { type: "str", optional: true },
        data: { type: "json", version: 2, fingerprint: "metadata" },
    },
};
const put = id => ({
    kind: "put", table, version: 1, columns: { data: 1 },
    row: { owner: "team", id, title: "задача-" + id, count: 10, ready: id !== 2, data: id === 1 ? null : { id } },
});
const tableSnapshot = [
    snapshot[0], definition, put(1), put(2),
    { kind: "index", table, name: "by_ready", columns: ["ready", "owner"] },
    ...snapshot.slice(1, -1), { kind: "end", writes: 6 },
];
const tableBatch = [
    { ...batch[0], writes: [
        ...batch[0].writes,
        put(3),
        { kind: "updateWhere", table, columns: {}, count: 2,
          where: { and: [{ eq: ["ready", true] }, { prefix: ["title", "задача"] }, { inArray: ["id", [1, 2, 3]] }] },
          set: { count: { add: [{ col: "count" }, 5] }, note: { coalesce: [{ col: "note" }, "ok"] },
                 title: { replacePrefix: [{ col: "title" }, "задача", "done"] } } },
        { kind: "update", table, key: { id: 1, owner: "team" }, columns: { data: 2 }, count: 1,
          set: { data: { json: { changed: true } }, count: { sub: [{ col: "count" }, 1] },
                 title: { when: [{ eq: ["count", 15] }, { concat: [{ col: "title" }, "!"] }, "bad"] } } },
    ] },
    { ...batch[1], writes: [
        ...batch[1].writes,
        { kind: "deleteWhere", table, where: { isNull: "note" }, count: 1 },
        { kind: "delete", table, key: { id: 3, owner: "team" }, count: 1 },
        { kind: "dropIndex", table, name: "by_ready" },
        { kind: "alter", table, version: 2, edit: { kind: "rename", from: "title", to: "name" } },
        { kind: "alter", table, version: 2, edit: { kind: "add", name: "score", column: { type: "int", default: 42 } } },
        { kind: "alter", table, version: 2, edit: { kind: "drop", name: "note" } },
        { kind: "index", table, name: "by_name", columns: ["name"] },
        { ...definition, version: 2, fingerprint: "tasks-v2", columns: {
            owner: { type: "str" }, id: { type: "int" }, name: { type: "str" }, count: { type: "int" },
            ready: { type: "bool" }, score: { type: "int", default: 42 }, data: definition.columns.data,
        } },
    ] },
];
const dir = resolve("chord/replica/testdata");
await mkdir(dir, { recursive: true });
for (const [name, data, encode, decode] of [
    ["snapshot", snapshot, encodeSnapshot, decodeSnapshot],
    ["batch", batch, encodeBatch, decodeBatch],
    ["tables", tableSnapshot, encodeSnapshot, decodeSnapshot],
    ["changes", tableBatch, encodeBatch, decodeBatch],
]) {
    const body = Buffer.concat(await Array.fromAsync(encode(data)));
    assert.deepEqual(await Array.fromAsync(decode([body])), data);
    await writeFile(resolve(dir, name + ".gz"), body);
}
