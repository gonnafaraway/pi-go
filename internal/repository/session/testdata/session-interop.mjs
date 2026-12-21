// Run by TestPiSessionInterop against the unmodified Pi npm distribution.
import assert from "node:assert/strict";
import { resolve, dirname } from "node:path";
import { pathToFileURL } from "node:url";

const [root, action, file] = process.argv.slice(2);
const source = resolve(root, "node_modules/@earendil-works/pi-coding-agent/dist/core/session-manager.js");
const { SessionManager } = await import(pathToFileURL(source).href);
const usage = {
    input: 12, output: 3, totalTokens: 15, cacheRead: 0, cacheWrite: 0,
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
};
const timestamp = Date.now();
const assistant = {
    role: "assistant", content: [{ type: "text", text: "original answer" }],
    provider: "openai", api: "openai-responses", model: "gpt-4o", usage,
    timestamp, stopReason: "stop",
};
const body = message => typeof message.content === "string" ? message.content : message.content.map(b => b.text).join("");
const tool = name => ({ name, description: name, parameters: { type: "object", properties: {} } });

if (action === "recover") {
    const s = SessionManager.open(file, dirname(file));
    assert.equal(s.getSessionId(), "interrupted");
    assert.deepEqual(s.buildSessionContext().messages.map(body), ["first", "second", "third"]);
    assert.equal(s.getBranch().at(-1).parentId, "b");
} else if (action === "create") {
    const s = SessionManager.create(file, file);
    s.appendModelChange("openai", "gpt-4o");
    s.appendThinkingLevelChange("low");
    s.appendMessage({ role: "system", content: "base", timestamp, sections: { z: "old", a: "keep" }, toolsAdded: [tool("read"), tool("edit")] });
    const first = s.appendMessage({ role: "user", content: "first", timestamp });
    s.appendMessage(assistant);
    s.appendLabelChange(first, "точка");
    s.appendSessionInfo("Pi → Go");
    s.appendCustomEntry("counter", { value: 42 });
    s.appendUsage("cache_warm", "openai", "gpt-4o", usage, "fixture");
    const kept = s.appendMessage({ role: "user", content: "unmodified", timestamp });
    s.appendMessage({ role: "system", content: "patch", timestamp, sections: { z: "changed", b: "extra" }, toolsRemoved: [{ name: "edit" }] });
    const branch = s.getLeafId();
    s.appendMessage({ ...assistant, stopReason: "toolUse", content: [{ type: "toolCall", id: "local", name: "read", arguments: { path: "go.mod" } }] });
    s.appendMessage({ role: "toolResult", toolCallId: "local", toolName: "read", content: [{ type: "text", text: "module demo" }], isError: false, timestamp });
    s.branchWithSummary(branch, "branch note", { readFiles: ["go.mod"] });
    const removed = s.appendMessage({ role: "user", content: "remove me", timestamp });
    s.appendContextEdit(removed, null);
    s.appendCustomMessageEntry("notice", "hidden", false, { raw: 7 });
    s.appendContextEdit(kept, { content: "исправлено" });
    s.appendCompaction("first summary", kept, 50, { fixture: "pi" });
    s.appendMessage({ role: "system", content: "more", timestamp, sections: { a: null, z: "last" }, toolsAdded: [tool("write")] });
    process.stdout.write(s.getSessionFile());
} else if (action === "check") {
    const s = SessionManager.open(file, dirname(file));
    const entries = s.getEntries();
    const context = s.buildSessionContext();
    const kinds = [...new Set(entries.map(e => e.type))].sort();
    assert.deepEqual(kinds, ["branch_summary", "compaction", "context_edit", "custom", "custom_message", "label", "message", "model_change", "session_info", "thinking_level_change", "usage"]);
    assert.equal(entries.find(e => e.type === "branch_summary").details.readFiles[0], "go.mod");
    assert.equal(entries.find(e => e.message?.role === "toolResult").message.toolCallId, "local");
    assert.equal(entries.find(e => e.type === "usage" && e.kind === "attempt").model, "gpt-4o");
    assert.equal(s.getSessionName(), "Go → Pi");
    assert.equal(s.getLabel(entries.find(e => e.message?.role === "user").id), "go bookmark");
    assert.equal(entries.find(e => e.customType === "go-state").data.author, "Go");
    assert.equal(entries.find(e => e.customType === "notice").details.raw, 7);
    assert.equal(entries.find(e => e.type === "usage").note, "fixture");
    assert.equal(entries.filter(e => e.type === "compaction").length, 2);
    assert.equal(context.thinkingLevel, "high");
    assert.deepEqual(context.model, { provider: "openai", modelId: "gpt-4o" });
    const roles = context.messages.map(m => m.role);
    assert.deepEqual(roles, ["system", "compactionSummary", "user", "assistant"]);
    const [system, summary, request, answer] = context.messages;
    assert.equal(body(system), "base\n\npatch\n\nmore");
    assert.deepEqual(Object.entries(system.sections), [["z", "last"], ["b", "extra"]]);
    assert.deepEqual(system.toolsAdded.map(t => t.name), ["read", "write"]);
    assert.equal(summary.summary, "Go summary");
    assert.equal(body(request), "Go question");
    assert.equal(body(answer), "Go answer");
    s.appendSessionInfo("round trip");
    s.appendMessage({ role: "user", content: "назад в Go", timestamp });
    process.stdout.write(s.getLeafId());
} else {
    throw Error("expected create, check or recover");
}
