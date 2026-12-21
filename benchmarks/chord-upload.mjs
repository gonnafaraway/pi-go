// Use the original uploadSession and compare its decision, saved state and trim position.
import { readFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { gunzipSync } from "node:zlib";

const file = path => pathToFileURL(resolve(process.argv[2], "packages", path)).href;
registerHooks({
    resolve(id, context, next) {
        if (id === "@earendil-works/pi-schema") return { url: file("schema/src/index.ts"), shortCircuit: true };
        if (id === "@earendil-works/pi-telemetry") return { url: file("telemetry/src/index.ts"), shortCircuit: true };
        return next(id, context);
    },
});
const { uploadSession } = await import(file("chord/src/sync/client.ts"));

const output = [];
for (const c of JSON.parse(readFileSync(0, "utf8"))) {
    let { floor, saved } = c;
    const batches = [];
    const source = {
        lastSeq: c.head,
        outbox: {
            get floor() { return floor; },
            read: async (after, limit) => c.commits.filter(row => row.seq > after).slice(0, limit),
            trim: async through => { floor = through; },
        },
    };
    const state = {
        get: async () => saved,
        set: async (_, value) => { saved = value; },
    };
    const store = {
        async putBatch(_, after, to, device, body) {
            if (c.reply.type === "created") {
                const chunks = [];
                for await (const chunk of body) chunks.push(chunk);
                batches.push(gunzipSync(Buffer.concat(chunks)).toString("utf8"));
            }
            return c.reply;
        },
    };
    const result = await uploadSession({ sessionId: "test", device: "go", source, store, state, context: {} });
    output.push({ result, saved, floor, batches });
}
process.stdout.write(JSON.stringify(output));
