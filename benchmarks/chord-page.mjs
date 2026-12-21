// Run Pi's page reader, SQL generation and cursor validation on real SQLite rows.
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";
import "./chord-client.mjs";

const source = name => pathToFileURL(resolve(process.argv[2], "packages/chord/src/store", name)).href;
const { readPage } = await import(source("page.ts"));
const { TableSql } = await import(source("sql.ts"));
const { rows, cases } = JSON.parse(readFileSync(0, "utf8"));
const db = new DatabaseSync(":memory:");
const table = "demo:pages";
db.exec('CREATE TABLE "demo:pages" (owner TEXT, id INTEGER, score INTEGER, title TEXT, PRIMARY KEY(owner,id))');
const put = db.prepare('INSERT INTO "demo:pages" VALUES (?,?,?,?)');
for (const row of rows) put.run(row.owner, row.id, row.score, row.title);
const columns = ["owner","id","score","title"].map(name => ({
    name, type: name === "id" || name === "score" ? "int" : "str",
}));
const sql = new TableSql(table, columns, columns.map(c => c.name), ["owner", "id"]);
const store = { read: read => read({ all: (sql, ...args) => db.prepare(sql).all(...args) }) };
const query = { table: {name: table}, column: name => columns.find(c => c.name === name) };
const results = [];
for (const c of cases) {
    const order = { columns: c.order, direction: c.direction };
    const plan = {
        table, order, query,
        select: ({after,limit}) => sql.select(c.where ?? undefined, order, after, limit, columns.map(c => c.name)),
    };
    const page = await readPage(store, plan, c.limit, c.after || undefined);
    results.push({ rows: page.stored, next: page.next || "" });
}
db.close();
process.stdout.write(JSON.stringify(results));
