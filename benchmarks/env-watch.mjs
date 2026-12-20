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
const { openProcess } = await import(file("env/src/process.ts"));
const { RemoteWatcher } = await import(file("env/src/watch.ts"));
const { openTerminal, attachTerminal, listTerminals, closeTerminal } = await import(file("env/src/terminal.ts"));
const connection = new Connection({ command: [resolve(binary)] });
const dir = await mkdtemp(join(tmpdir(), "pi-env-watch-"));
const nested = join(dir, "проект");
const before = join(nested, "before.txt");
const after = join(nested, "after.txt");
let watcher;
const events = [];
const paths = () => events.flatMap(e => e.paths ?? []);
async function checkProcess() {
    const stdout = [];
    const stderr = [];
    const options = {
        cwd: nested, inheritEnv: false, env: { TEST_RAW: "yes" },
        onStdout: data => stdout.push(Buffer.from(data)),
        onStderr: data => stderr.push(Buffer.from(data)),
        argv: [process.execPath, "-e", `
            if (process.stdin.isTTY || process.env.TEST_RAW !== "yes") process.exit(83);
            process.stderr.write(Buffer.from([0, 0xff, 13, 10]));
            process.exitCode = 23;
            process.stdin.pipe(process.stdout);
        `],
    };
    const child = await openProcess(connection, options);
    assert(child.pid > 0);
    const data = Buffer.alloc(5 * 1024 * 1024 + 19);
    for (let i = 0; i < data.length; i++) data[i] = i % 256;
    child.write(data);
    child.write("π");
    child.closeStdin();
    assert.equal(await child.exited, 23);
    assert.deepEqual(Buffer.concat(stdout), Buffer.concat([data, Buffer.from("π")]));
    assert.deepEqual(Buffer.concat(stderr), Buffer.from([0, 0xff, 13, 10]));
    await assert.rejects(openProcess(connection, { ...options, argv: [join(nested, "missing-program")] }),
        { code: "spawn_error" });
    const waiting = await openProcess(connection, {
        ...options, argv: [process.execPath, "-e", "setTimeout(()=>{}, 30000)"],
    });
    waiting.write(data);
    waiting.close();
    await assert.rejects(waiting.exited, { code: "aborted" });
    assert.equal((await connection.request("lstat", { path: after })).json.size, 7);
    console.log("PASS: original Pi RemoteProcess, 5 MiB binary echo, stderr, EOF, spawn error and cancellation");
}

async function checkKeptTerminal() {
    const scope = "test/" + dir;
    const tag = { branch: "ветка", tab: 5 };
    const first = new Connection({ command: [resolve(binary)] });
    let id;
    try {
        const program = `
            process.stdout.write("persistent-ready");
            process.stdin.once("data", chunk => {
                process.stdout.write("reconnected=" + chunk.toString().trim() + "\\n", () => process.exit(17));
            });
            setTimeout(() => process.exit(92), 12000);
        `;
        let output = "";
        let offset = 0;
        const terminal = await openTerminal(first, {
            cwd: nested, argv: [process.execPath, "-e", program], cols: 80, rows: 24,
            keep: { scope, tag },
            onData(bytes, at) {
                assert.equal(at, offset);
                offset += bytes.length;
                output += Buffer.from(bytes).toString();
            },
        });
        id = terminal.kept;
        assert.match(id, /^[a-z2-7]{12}$/);
        const deadline = Date.now() + 7000;
        while (!output.includes("persistent-ready")) {
            assert(Date.now() < deadline, "kept program did not start " + JSON.stringify(output.slice(-300)));
            await delay(20);
        }
        terminal.resize(101, 34);
        await terminal.foreground();
        const lost = terminal.exited.catch(error => error);
        await first.close();
        assert(await lost instanceof Error);
        assert.deepEqual(await listTerminals(connection, scope + "-other"), []);
        const [entry] = await listTerminals(connection, scope);
        assert.equal(entry.id, id);
        assert.equal(entry.pid, terminal.pid);
        assert.equal(entry.exitCode, null);
        assert.equal(entry.cols, 101);
        assert.deepEqual(entry.tag, tag);
        const chunks = [];
        const replay = await attachTerminal(connection, {
            scope, id, from: 0, onData(bytes) { chunks.push(bytes); },
        });
        assert.equal(replay.attached.skipped, 0);
        assert(replay.attached.end >= offset);
        let next = offset;
        const live = await attachTerminal(connection, {
            scope, id, from: offset, onData(bytes, at) {
                assert.equal(at, next);
                next += bytes.length;
            },
        });
        live.write("again\r");
        assert.deepEqual(await Promise.all([live.exited, replay.exited]), [17, 17]);
        assert(Buffer.concat(chunks).toString().includes("reconnected=again"));
        const [ended] = await listTerminals(connection, scope);
        assert.equal(ended.end, next);
        assert.equal(ended.exitCode, 17);
        const late = await attachTerminal(connection, {
            scope, id, from: next - 3, onData() {},
        });
        assert.equal(late.attached.from, next - 3);
        assert.equal(await late.exited, 17);
        await closeTerminal(connection, scope, id);
        id = undefined;
        assert.deepEqual(await listTerminals(connection, scope), []);
        console.log("PASS: kept terminal across daemon exit, two readers, offsets, replay and cleanup");
    } finally {
        await first.close();
        if (id) await closeTerminal(connection, scope, id);
    }
}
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
    await checkProcess();
    await checkTerminal();
    await checkKeptTerminal();
} finally {
    await watcher?.stop({});
    await connection.close();
    await rm(dir, { recursive: true, force: true, maxRetries: 3 });
}
