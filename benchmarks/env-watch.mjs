// Run Pi's Connection, RemoteWatcher and RemoteTerminal against the Go daemon.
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
const { openTerminal } = await import(file("env/src/terminal.ts"));
const connection = new Connection({ command: [resolve(binary)] });
const dir = await mkdtemp(join(tmpdir(), "pi-env-watch-"));
const nested = join(dir, "проект");
const before = join(nested, "before.txt");
const after = join(nested, "after.txt");
let watcher;
const events = [];
const paths = () => events.flatMap(e => e.paths ?? []);
async function checkTerminal() {
    const program = `
        if (!process.stdin.isTTY || !process.stdout.isTTY) process.exit(91);
        process.stdout.write("fixture-ready");
        process.stdin.once("data", chunk => {
            process.stdout.write("answer=" + chunk.toString().trim() + "\\n", () => process.exit(7));
        });
        setTimeout(() => process.exit(92), 8000);
    `;
    let size = 0;
    const chunks = [];
    const output = () => Buffer.concat(chunks).toString();
    const terminal = await openTerminal(connection, {
        cwd: nested, argv: [process.execPath, "-e", program], cols: 80, rows: 24,
        onData(bytes, offset) {
            assert.equal(offset, size);
            size += bytes.length;
            chunks.push(bytes);
        },
    });
    try {
        assert(terminal.pid > 0);
        const deadline = Date.now() + 5000;
        while (!output().includes("fixture-ready")) {
            assert(Date.now() < deadline, "terminal did not become ready");
            await delay(20);
        }
        const front = await terminal.foreground();
        assert(["program", "unknown"].includes(front.kind));
        terminal.resize(104, 35);
        terminal.write("hello\r");
        assert.equal(await terminal.exited, 7);
        assert(output().includes("answer=hello"), JSON.stringify(output()));
    } finally {
        terminal.close();
    }
    const waiting = await openTerminal(connection, {
        cwd: dir, argv: [process.execPath, "-e", "setTimeout(()=>{}, 10000)"],
        cols: 80, rows: 24, onData() {},
    });
    waiting.close();
    await assert.rejects(waiting.exited, error => error.code === "aborted");
    console.log("PASS: original Pi RemoteTerminal, raw output, input, foreground, resize, exit and cancellation");
}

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
    await checkTerminal();
} finally {
    await watcher?.stop({});
    await connection.close();
    await rm(dir, { recursive: true, force: true, maxRetries: 3 });
}
