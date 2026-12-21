// Exercise the original Pi file store on a disposable two-provider fixture.
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [root, path] = process.argv.slice(2);
const source = resolve(root, "node_modules/@earendil-works/pi-coding-agent/dist/core/models-store.js");
const { FileModelsStore } = await import(pathToFileURL(source).href);
const store = new FileModelsStore(path);
const catalog = await store.read("demo");
assert.equal(catalog.source, "test-fixture");
assert.equal(catalog.models[0].id, "online");
assert.equal(catalog.models[0].vendorField, "value");
await store.write("demo", { ...catalog, models: [{ id: "from-pi" }], checkedAt: 200 });
