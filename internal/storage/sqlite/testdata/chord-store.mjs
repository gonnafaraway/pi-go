// Exchange the same SQLite database with the original Chord store.
import { DatabaseSync } from "node:sqlite";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import assert from "node:assert/strict";

const [root, path, mode] = process.argv.slice(2);
const source = resolve(root, "packages/chord/src/store/schema.ts");
const { applyStoreSchema, STORE_SCHEMA } = await import(pathToFileURL(source).href);
const db = new DatabaseSync(path);
const adapter = {
    get: (sql, ...args) => db.prepare(sql).get(...args),
    run: (sql, ...args) => db.prepare(sql).run(...args),
    exec: sql => db.exec(sql),
    async transaction(fn) {
        db.exec("BEGIN IMMEDIATE");
        try {
            await fn(this);
            db.exec("COMMIT");
        } catch (error) {
            db.exec("ROLLBACK");
            throw error;
        }
    },
};
try {
    if (mode === "create") {
        await applyStoreSchema(adapter);
        db.exec("UPDATE chord_meta SET last_seq=11,next_id=19,outbox=1,outbox_floor=5");
        db.exec("INSERT INTO chord_outbox(seq,format,next_id,writes) VALUES (11,1,19,'[]')");
    } else if (STORE_SCHEMA < 4) {
        await assert.rejects(applyStoreSchema(adapter), /newer than supported/);
    } else {
        const row = await applyStoreSchema(adapter);
        assert.equal(row.next_id, 23);
        assert.equal(row.last_seq, 12);
        assert.equal(row.outbox, 1);
        assert.equal(row.outbox_floor, 5);
        assert.equal(db.prepare("SELECT writes FROM chord_outbox WHERE seq=12").get().writes, "[]");
        assert.equal(db.prepare("SELECT host FROM chord_documents WHERE id=2").get().host, "dev");
    }
} finally {
    db.close();
}
