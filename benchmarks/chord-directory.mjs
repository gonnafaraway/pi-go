// Exercise Pi's actual FileSystemSyncRemote in an isolated test directory.
// The host below only translates Node filesystem calls to SyncFileSystem results.
import assert from "node:assert/strict";
import { appendFile, mkdir, open, readFile, readdir, rename, rm, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [checkout, root, fixtures, local] = process.argv.slice(2);
const source = name => pathToFileURL(resolve(checkout,"packages/chord/src/sync",name + ".ts")).href;
const { FileSystemSyncRemote } = await import(source("filesystem"));
const { remoteHistory, remoteHead, SYNC_PROTOCOL } = await import(source("remote"));
const result = fn => async (...args) => {
    try { return { ok: true, value: await fn(...args) }; }
    catch (error) {
        if (error.code === "ENOENT") error.code = "not_found";
        return { ok: false, error };
    }
};
const host = {
    joinPath: result(parts => join(...parts)),
    readTextFile: result(path => readFile(path, "utf8")),
    readBinaryFile: result(path => readFile(path)),
    writeFile: result((path, bytes) => writeFile(path, bytes)),
    appendFile: result((path, bytes) => appendFile(path, bytes)),
    renameFile: result((from, to) => rename(from, to)),
    createDir: result((path, options) => mkdir(path, options)),
    listDir: result(async path => (await readdir(path, { withFileTypes: true })).map(entry => ({
        name: entry.name, kind: entry.isDirectory() ? "directory" : "file",
    }))),
    remove: result((path, options) => rm(path, options)),
    flushDir: result(() => {}),
    flushFile: result(async path => {
        const f = await open(path, "r+");
        try { await f.sync(); } finally { await f.close(); }
    }),
    openBinaryReader: result(async path => {
        const f = await open(path, "r");
        return {
            read: result(async (position, length) => {
                const b = Buffer.alloc(length);
                const { bytesRead } = await f.read(b, 0, length, position);
                return b.subarray(0, bytesRead);
            }),
            close: () => f.close(),
        };
    }),
};

const remote = new FileSystemSyncRemote(host, root);
const snapshot = await readFile(join(fixtures, "snapshot.gz"));
const batch = await readFile(join(fixtures, "batch.gz"));
const ctx = {};
const { FileSyncStateStore } = await import(source("state"));
const state = new FileSyncStateStore(host, local);
assert.deepEqual(await state.get("from-go", ctx), { syncedHead: 3, syncedHash: "sample" });
await state.set("from-pi", { syncedHead: 1, pulling: 3 }, ctx);
assert.equal(SYNC_PROTOCOL, 1);
const listing = await remote.list("from-go", ctx);
assert.equal(remoteHead(listing), 3);
assert.deepEqual(remoteHistory(listing), {
    snapshot: 1, batches: [{ after: 1, to: 3, device: "go" }], head: 3,
});
assert.equal(await remote.getBatch("from-go", 0, ctx), undefined);
assert.deepEqual(await remote.getMeta("from-go", ctx), { title: "Тест" });
const summary = (await remote.sessions(undefined, ctx)).sessions.find(s => s.id === "from-go");
assert.equal(summary.headDevice, "go");
assert.equal(summary.head, 3);
assert(summary.headAt > 0);
async function read(body) {
    const chunks = [];
    for await (const chunk of body) chunks.push(chunk);
    return Buffer.concat(chunks);
}
assert.deepEqual(await read(await remote.getSnapshot("from-go", 1, ctx)), snapshot);
assert.deepEqual(await read(await remote.getBatch("from-go", 1, ctx)), batch);
assert.deepEqual(await remote.putBatch("from-go", 1, 4, "pi", [], ctx), { type: "exists", to: 3, device: "go" });
await remote.putMeta("from-pi", { title: "Сессия" }, ctx);
assert.deepEqual(await remote.putBatch("from-pi", 0, 1, "pi", [snapshot], ctx, { archive: true }), { type: "created" });
assert.deepEqual(await remote.putBatch("from-pi", 1, 3, "pi", [batch], ctx), { type: "created" });
const plans = [];
for (const batches of [
    [{ after: 0, to: 2, device: "a" }, { after: 2, to: 5, device: "b" }],
    [{ after: 0, to: 2, device: "a" }, { after: 2, to: 5, device: "b", archive: true }],
]) {
    for (const snapshots of [[], [2], [2, 5]]) {
        const listing = { batches, snapshots };
        for (const from of [0, 1, 2, 3, 5]) {
            plans.push({ listing, from, expected: remoteHistory(listing, from) });
        }
    }
}
process.stdout.write(JSON.stringify(plans));
