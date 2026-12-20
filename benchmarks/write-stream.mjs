// Compare every prefix of simulated write arguments with Pi's incremental parser.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const path = resolve(process.argv[2], "node_modules/@earendil-works/pi-ai/dist/utils/streaming-json.js");
const { StreamingJsonParser } = await import(pathToFileURL(path).href);
const inputs = JSON.parse(readFileSync(0, "utf8"));
const frames = [];
for (const input of inputs) {
    const parser = new StreamingJsonParser();
    for (const piece of input) {
        parser.append(piece);
        const snapshot = parser.snapshot();
        frames.push([snapshot?.file_path ?? snapshot?.path ?? "", snapshot?.content ?? ""]);
    }
}
process.stdout.write(JSON.stringify(frames));
