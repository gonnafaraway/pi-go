// Run only with temporary credential files created by Go integration tests.
import assert from "node:assert/strict";
import { readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const [root, path, server] = process.argv.slice(2);
const moduleFile = resolve(root, "node_modules/@earendil-works/pi-coding-agent/dist/extensions/mcp/oauth.js");
const { McpOAuthCredentialStore } = await import(pathToFileURL(moduleFile).href);
// Inject an isolated backend so the original client never opens a real agent directory.
const store = new McpOAuthCredentialStore({
    withLock(update) {
        const { next, result } = update(readFileSync(path, "utf8"));
        if (next !== undefined) writeFileSync(path, next);
        return result;
    },
});
const action = process.argv[5];
if (["sign-in", "switch", "sign-out"].includes(action)) {
    assert.equal(JSON.parse(readFileSync(path, "utf8")).fixture.test, true);
    assert.equal(new URL(server).hostname, "127.0.0.1");
    if (action === "sign-out") {
        assert.equal(store.remove("docs", server), true);
        process.exit(0);
    }
    await store.forServer("docs", server).save({
        serverUrl: server,
        tokens: { access_token: action === "switch" ? "second-account" : "external-login", token_type: "Bearer" },
    });
    process.exit(0);
}
const account = store.forServer("my-docs", server);
const state = await account.load();
assert.equal(state.serverUrl, server);
assert.equal(state.tokens.access_token, "session-b");
assert.equal(state.tokens.refresh_token, "rotation-b");
assert.equal(state.clientInformation.client_id, "registered");
assert.equal(state.discovery.resourceMetadata.resource, new URL("/tools", server).href);
assert.equal(store.tokens("another", server), undefined);
state.tokens.access_token = "written-by-pi";
await account.save(state);
