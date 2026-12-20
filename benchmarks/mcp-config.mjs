// Compare decisions without connecting to any of the fixture servers.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const path = resolve(process.argv[2], "node_modules/@earendil-works/pi-coding-agent/dist/core/mcp-servers.js");
const { validateMcpServerConfig } = await import(pathToFileURL(path).href);
const fixtures = JSON.parse(readFileSync(0, "utf8"));
const accepted = fixtures.map(({ name, config }) => typeof validateMcpServerConfig(name, config) !== "string");
process.stdout.write(JSON.stringify(accepted));
