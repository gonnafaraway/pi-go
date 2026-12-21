// Replay the same commit timestamps as the Go virtual-clock tests.
import { readFileSync } from "node:fs";
import { FlushScheduler } from "./chord-client.mjs";

const reports = [];
for (const { times, failures, end, cap } of JSON.parse(readFileSync(0, "utf8"))) {
    let now = 0;
    let timer;
    let failed = 0;
    const attempts = [];
    const scheduler = new FlushScheduler({
        now: () => now,
        setTimer(callback, delay) {
            timer = { callback, at: now + delay };
            return () => { timer = undefined; };
        },
        maxRetryMs: cap || undefined,
        flush: async () => {
            attempts.push(now);
            if (attempts.length <= failures) throw new Error("offline");
        },
        onError: () => failed++,
    });
    async function advance(to) {
        while (timer && timer.at <= to) {
            const { at, callback } = timer;
            now = at;
            timer = undefined;
            callback();
            await new Promise(resolve => setImmediate(resolve));
        }
        now = to;
    }
    for (const [at, urgent] of times) {
        await advance(at);
        scheduler.notify(Boolean(urgent));
    }
    await advance(end);
    await scheduler.close();
    reports.push({ attempts, failed });
}
process.stdout.write(JSON.stringify(reports));
