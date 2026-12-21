import { registerHooks } from "node:module";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const file = path => pathToFileURL(resolve(process.argv[2], "packages", path)).href;
registerHooks({
    resolve(id, context, next) {
        if (id === "@earendil-works/pi-schema") return { url: file("schema/src/index.ts"), shortCircuit: true };
        if (id === "@earendil-works/pi-telemetry") return { url: file("telemetry/src/index.ts"), shortCircuit: true };
        return next(id, context);
    },
});
export const { uploadSession, FlushScheduler } = await import(file("chord/src/sync/client.ts"));
