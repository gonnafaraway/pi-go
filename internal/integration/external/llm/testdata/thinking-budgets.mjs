// Compare the budgeting helpers shipped in the pinned Pi AI package.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const dist = resolve(process.env.PI_TEST_PI_NPM, "node_modules/@earendil-works/pi-ai/dist");
const load = name => import(pathToFileURL(resolve(dist, name + ".js")).href);
const { clampMaxTokensToContext, clampThinkingBudgetToAnswerRoom, thinkingBudgetForLevel } = await load("api/simple-options");
const { getGoogleBudget } = await load("api/google-shared");
const { estimateContextTokens } = await load("utils/estimate");

const rows = JSON.parse(readFileSync(0, "utf8"));
for (const [index, row] of rows.entries()) {
    const { level, budgets, model, messages } = row;
    const context = { messages };
    const input = estimateContextTokens(context).tokens;
    const output = clampMaxTokensToContext(model, context, model.maxTokens);
    const budget = clampThinkingBudgetToAnswerRoom(thinkingBudgetForLevel(level, budgets), output);
    const google = getGoogleBudget(model, level === "max" ? "high" : level, budgets);
    assert.deepEqual(row.got, { input, output, budget, google }, "budget row " + index);
}
console.log("Pi AI and Go agreed on", rows.length, "budget cases.");
