// Compare the final chat catalog from a profile with Pi's provider composer.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const path = resolve(process.env.PI_TEST_PI_NPM, "node_modules/@earendil-works/pi-coding-agent/dist/core/provider-composer.js");
const { composeModelProvider } = await import(pathToFileURL(path).href);
const { config, actual } = JSON.parse(readFileSync(0, "utf8"));
const provider = composeModelProvider("local", undefined, { getProvider: () => config }, undefined);
const expected = provider.getModels();
assert.equal(actual.length, expected.length);
for (const model of expected) {
    const row = actual.find(m => m.id === model.id);
    for (const key of ["name", "input", "reasoning", "contextWindow", "maxTokens", "compat", "thinkingLevelMap"]) {
        assert.deepEqual(row[key], model[key], model.id + "." + key);
    }
    for (const key of ["input", "output", "cacheRead", "cacheWrite"]) {
        assert.equal(row.cost[key], model.cost[key], model.id + ".cost." + key);
    }
}
console.log("Pi agreed on", expected.length, "configured models.");
