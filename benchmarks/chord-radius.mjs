// Use Pi Roam's own Radius adapter against the loopback server started by Go.
import { existsSync, readFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [checkout, gateway] = process.argv.slice(2);
const file = path => pathToFileURL(resolve(checkout, path)).href;
registerHooks({
    resolve(id, context, next) {
        if (id === "@earendil-works/p4/v1/server" || id === "@earendil-works/pi-roam/v1/server") {
            return { url: file("packages/chord/src/sync/remote.ts"), shortCircuit: true };
        }
        return next(id, context);
    },
});
const app = existsSync(resolve(checkout, "apps/roam/plugins/backup/radius-remote.ts")) ? "apps/roam" : "apps/p4";
const { RadiusSyncRemote } = await import(file(app + "/plugins/backup/radius-remote.ts"));
let serial = 0;
const remote = new RadiusSyncRemote(async () => ({
    gateway, serverId: "test server", token: "fixture-" + ++serial,
}));
const id = "тест/一";
const ctx = {};
async function text(body) {
    if (!body) return null;
    const chunks = [];
    for await (const chunk of body) chunks.push(chunk);
    return Buffer.concat(chunks).toString();
}
async function* upload() { yield Uint8Array.of(1, 2, 3); }
const actions = {
    upload: () => remote.putBatch(id, 1, 4, "ignored", upload(), ctx, { archive: true }),
    list: () => remote.list(id, ctx),
    page: () => remote.sessions(undefined, ctx),
    next: () => remote.sessions("9", ctx),
    meta: () => remote.getMeta(id, ctx),
    update: () => remote.putMeta(id, { title: "Тест" }, ctx),
    delete: () => remote.deleteSession(id, ctx),
    snapshot: async () => text(await remote.getSnapshot(id, 4, ctx)),
    batch: async () => text(await remote.getBatch(id, 1, ctx)),
};
const results = [];
for (const name of JSON.parse(readFileSync(0, "utf8"))) {
    try {
        results.push((await actions[name]()) ?? null);
    } catch (error) {
        if (error.status) results.push({ status: error.status, code: error.code });
        else if (error.message.includes("malformed")) results.push("malformed");
        else throw error;
    }
}
process.stdout.write(JSON.stringify(results));
