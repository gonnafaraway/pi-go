// Run the checked-out Pi converters directly. All content stays in memory.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const root = process.argv[2];
const load = name => import(pathToFileURL(resolve(root, "packages/mcp/src", name)).href);
const { toMcpModelContent } = await load("model-content.ts");
const { limitMcpContent } = await load("output-limit.ts");
const fixtures = JSON.parse(readFileSync(0, "utf8"));
const results = [];
for (const content of fixtures) {
    const saved = {};
    const saveOutput = async (data, ext) => {
        saved[ext] = Buffer.from(data).toString("base64");
        return "fixture" + ext;
    };
    const converted = await toMcpModelContent("docs", { content }, {
        readResourceTool: "read_mcp_resource",
        saveOutput,
    });
    const output = await limitMcpContent(converted, saveOutput);
    results.push({ content: output.content, saved });
}
process.stdout.write(JSON.stringify(results));
