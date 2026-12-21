// Exercise Pi Roam's real socket, pipe handshake and messages without launching
// plugins. Only the status validator is needed from the application file store.
import { existsSync, readFileSync } from "node:fs";
import { registerHooks, stripTypeScriptTypes } from "node:module";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [checkout, dir, mode] = process.argv.slice(2);
const file = p => pathToFileURL(resolve(checkout, p)).href;
const app = existsSync(resolve(checkout, "apps/roam/src/local-socket.ts")) ? "apps/roam" : "apps/p4";
const source = readFileSync(resolve(checkout, app, "src/files.ts"), "utf8");
const check = source.match(/export function isFailedStarts[^]*?\n\}/)?.[0];
if (!check) throw new Error("Missing Pi Roam failed-start validator");
const modules = new Map([
    ["@earendil-works/chord/context", file("packages/chord/src/context/index.ts")],
    ["@earendil-works/pi-telemetry", file("packages/telemetry/src/index.ts")],
    ["@earendil-works/chord/workers/child", file("packages/chord/src/node/workers/lock.ts")],
    ["./files.ts", "data:text/javascript," + encodeURIComponent(stripTypeScriptTypes(check))],
]);
registerHooks({
    resolve(id, context, next) {
        return modules.has(id) ? {url: modules.get(id), shortCircuit: true} : next(id, context);
    }
});
const { takeSocket, serverSocket, askServer } = await import(file(app + "/src/local-socket.ts"));
const { BACKGROUND_CONTEXT } = await import("@earendil-works/chord/context");
if (mode === "client") {
    const calls = [{kind:"status"}, {kind:"command",name:"echo",args:{label:"мир"}},
        {kind:"command",name:"unknown"}, {kind:"command",name:"fail"}];
    const results = [];
    for (const call of calls) results.push(await askServer(dir, call, 5000));
    process.stdout.write(JSON.stringify(results));
} else {
    let count = 0;
    const held = await takeSocket(serverSocket(dir), BACKGROUND_CONTEXT, async request => {
        if (request.kind === "status") {
            if (++count === 1) return {kind:"starting",pid:123,workers:[],step:"loading the plugins"};
            return {kind:"running",pid:123,workers:[234],port:4321,version:"fixture",startedAt:1700000000000,
                applying:{on:"reload",since:1700000000412},failedStarts:[{at:123,exit:"test"}],failing:["demo"]};
        }
        switch (request.name) {
            case "echo": return {kind:"answer",value:request.args};
            case "owner-link": return {kind:"answer",value:"http://127.0.0.1:4321/_pi-roam/sign-in/owner/#fixture"};
            case "fail": return {kind:"failed",error:"private failure details"};
            default: return {kind:"unknown",name:request.name};
        }
    });
    if (held.kind !== "taken") throw new Error("socket already held");
    console.log("ready");
    for await (const _ of process.stdin) break;
    await held.socket.release();
}
