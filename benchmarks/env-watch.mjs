// Run Pi's Connection and RemoteWatcher against the Go daemon.
import assert from "node:assert/strict";
import { mkdtemp, mkdir, rename, rm, writeFile } from "node:fs/promises";
import { registerHooks } from "node:module";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { pathToFileURL } from "node:url";

const [root, binary] = process.argv.slice(2);
assert(root && binary, "Pass the Pi source checkout and the pi-env binary");
const file = path => pathToFileURL(resolve(root, "packages", path)).href;
registerHooks({
    resolve(id, context, next) {
        if (id === "@earendil-works/pi-durable/env") {
            return { url: file("durable/src/env/index.ts"), shortCircuit: true };
        }
        return next(id, context);
    },
});
const { Connection } = await import(file("env/src/connection.ts"));
const { RemoteWatcher } = await import(file("env/src/watch.ts"));
const connection = new Connection({ command: [resolve(binary)] });
const dir = await mkdtemp(join(tmpdir(), "pi-env-watch-"));
const nested = join(dir, "проект");
const before = join(nested, "before.txt");
const after = join(nested, "after.txt");
let watcher;
const events = [];
const paths = () => events.flatMap(e => e.paths ?? []);
async function waitFor(path) {
    const deadline = Date.now() + 5000;
    while (!paths().includes(path)) {
        assert(events.every(e => e.kind === "paths"), JSON.stringify(events));
        assert(Date.now() < deadline, "Missing " + path + " in " + JSON.stringify(events));
        await delay(20);
    }
}
try {
    await mkdir(nested);
    watcher = await RemoteWatcher.open(connection, [{
        path: dir, recursive: true, exclude: { hidden: true, names: ["ignored.txt"] },
    }], e => events.push(e), { mode: "polling", pollIntervalMs: 25, maxDirectories: 2 });
    assert.equal(watcher.mode, "polling");
    await writeFile(join(dir, ".hidden"), "ignored");
    await writeFile(join(nested, "ignored.txt"), "ignored");
    await writeFile(before, "hello");
    await waitFor(before);
    await rename(before, after);
    await waitFor(after);
    assert.deepEqual(new Set(paths()), new Set([before, after]));
    await watcher.stop({});
    const count = events.length;
    await writeFile(after, "stopped");
    const { json } = await connection.request("lstat", { path: after });
    assert.equal(json.size, 7);
    await delay(100);
    assert.equal(events.length, count);
    console.log("PASS: original Pi RemoteWatcher, nested Unicode paths, exclusions, rename, stop and lstat");
} finally {
    await watcher?.stop({});
    await connection.close();
    await rm(dir, { recursive: true, force: true, maxRetries: 3 });
}
