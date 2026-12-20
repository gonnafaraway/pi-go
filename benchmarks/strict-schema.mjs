// Compare Go results with the installed Pi AI package without contacting a model.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const path = resolve(process.env.PI_TEST_PI_NPM, "node_modules/@earendil-works/pi-ai/dist/api/constrained-sampling.js");
const { makeStrictJsonSchema } = await import(pathToFileURL(path).href);
const cases = JSON.parse(readFileSync(0, "utf8"));
for (const { input, output } of cases) {
    let expected;
    try {
        expected = makeStrictJsonSchema(input);
    } catch {
        expected = null;
    }
    assert.deepEqual(output, expected, JSON.stringify(input));
}
console.log("Pi and Go agree on", cases.length, "strict schemas.");
