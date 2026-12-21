// Exercise Pi's original HTTP transport with deterministic challenge responses.
import assert from "node:assert/strict";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const path = resolve(process.argv[2], "packages/mcp/src/transports/streamable-http.ts");
const { StreamableHttpTransport } = await import(pathToFileURL(path).href);
const cases = JSON.parse(process.argv[3]);
const results = [];
for (const test of cases) {
    const trace = [];
    let token = "old";
    const transport = new StreamableHttpTransport({
        url: "https://fixture.invalid/mcp",
        openGetStream: false,
        authProvider: {
            token: async () => { trace.push("token"); return token; },
            onUnauthorized: async ({ response, token: sent }) => {
                trace.push("refresh " + response.status + " " + sent);
                token = "new";
            },
        },
        fetch: async (_url, init) => {
            const auth = new Headers(init.headers).get("Authorization");
            trace.push(init.method + " " + auth);
            if (init.method === "DELETE") return new Response(null, { status: 204 });
            const payload = JSON.parse(init.body);
            assert.equal(payload.method, "initialize");
            if (token === "old" || test.repeat) {
                return new Response(null, { status: test.status, headers: { "WWW-Authenticate": test.header } });
            }
            return Response.json({ jsonrpc: "2.0", id: 1, result: { protocolVersion: "2025-06-18" } }, {
                headers: { "Mcp-Session-Id": "fixture" },
            });
        },
    });
    await transport.start();
    try {
        await transport.send({ jsonrpc: "2.0", id: 1, method: "initialize", params: {} });
        trace.push("ok");
    } catch (e) {
        if (e.status !== test.status && e.statusCode !== test.status) throw e;
        trace.push("rejected");
    }
    await transport.close();
    results.push(trace);
}
console.log(JSON.stringify(results));
