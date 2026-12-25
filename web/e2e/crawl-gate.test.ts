// node --test e2e/crawl-gate.test.ts (from web/)
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test, type TestContext } from "node:test";

import { compare, inPart, keyOf, pagesReaching, routeFilter, type Finding } from "./crawl-gate.ts";

const BASE = "http://localhost";
const repo = new URL("../../", import.meta.url).pathname;
const router = readFileSync(`${repo}web/src/Router.tsx`, "utf8");

test("a moved, resized or re-numbered element keeps its key", () => {
  const f = (url: string, detail: string) => keyOf({ role: "owner", config: "touch", url, kind: "tap-target", detail }, BASE);
  assert.equal(f("/default/tickets/ACME-1", '24x24 h4>button[New ticket in Backlog] "Backlog 3"'), f("/default/tickets/ACME-9", '30x20 h4>button[New ticket in Backlog] "Backlog 12"'));
  assert.equal(f("/default/board", "24x24 button[New]"), "owner touch /default/board tap-target button[New]");
});

test("an off-token colour is keyed by the colour, not the first element that showed it", () => {
  const k = (detail: string) => keyOf({ role: "owner", config: "light", url: "/default", kind: "off-token-colour", detail }, BASE);
  assert.equal(k("background oklab(0.98 0 0) on footer"), k("background oklab(0.98 0 0) on aside"));
});

test("a new finding fails, and a fixed one names the baseline line to delete only where its page was crawled", () => {
  const baseline = "# comment\nowner 768 /default tap-target a\nowner 768 /default/board tap-target b\nowner 768 /default/docs tap-target c\n";
  const { added, fixed } = compare(baseline, new Set(["owner 768 /default tap-target a", "owner 768 /default tap-target z"]), new Set(["owner 768 /default", "owner 768 /default/board"]));
  assert.deepEqual(added, ["owner 768 /default tap-target z"]);
  assert.deepEqual(fixed, [{ line: 3, key: "owner 768 /default/board tap-target b" }]);
});

test("a page's own file selects its routes, a shell file or an unknown file selects every route", () => {
  const board = routeFilter(pagesReaching(["web/src/pages/BoardPage.tsx"], repo), router, "default");
  assert.ok(board("/default/board"));
  assert.ok(board("/default/board/abc"));
  assert.ok(!board("/default/docs"));
  assert.ok(!board("/settings"));
  assert.equal(pagesReaching(["web/src/Layout.tsx"], repo), null);
  assert.equal(pagesReaching(["web/src/index.css"], repo), null);
  assert.equal(pagesReaching(["web/e2e/crawl.ts"], repo), null);
  const home = routeFilter(new Set(["HomePage"]), router, "default");
  assert.ok(home("/default"));
  assert.ok(!home("/default/board"));
});

// Runs crawl.ts itself over one page served here in place of the app.
const crawl = async (t: TestContext, body: string) => {
  const server = createServer((req, res) => {
    const api = req.url === "/api/workspaces";
    res.setHeader("Content-Type", api ? "application/json" : "text/html").end(api ? '[{"slug":"acme"}]' : `<!doctype html><title>Acme</title><link rel="icon" href="data:,">${body}`);
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const out = mkdtempSync(join(tmpdir(), "crawl-"));
  t.after(() => {
    server.close();
    rmSync(out, { recursive: true });
  });
  const child = spawn(process.execPath, [`${repo}web/e2e/crawl.ts`, "--only", "owner", "--configs", "1440", "--urls", "/acme/board"], {
    env: { ...process.env, NEXUL_BASE_URL: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, OWNER_TOKEN: "ses_alice", CRAWL_OUT: out },
    signal: t.signal,
  });
  let stderr = "";
  child.stderr.on("data", (d) => (stderr += d));
  const [code] = await once(child, "close");
  const findings = (): Finding[] => JSON.parse(readFileSync(join(out, "crawl-report.json"), "utf8")).findings;
  return { code, stderr, findings };
};

test("the parts of a split crawl visit every role and configuration once between them, and each discovers the pages", () => {
  for (const parts of [1, 2, 3, 5]) {
    const visits = (role: number, config: number) => Array.from({ length: parts }, (_, p) => inPart(role, config, 7, p + 1, parts)).filter(Boolean).length;
    for (const role of [0, 1]) {
      assert.deepEqual([0, 1, 2, 3, 4, 5, 6].map((c) => visits(role, c)), [parts, 1, 1, 1, 1, 1, 1]);
    }
  }
});

test("text fading in is measured at the opacity it settles at, and text that stays faint is still found", { timeout: 60_000 }, async (t) => {
  // steps() holds the low opacity until the fade ends, so a measurement during it always reads low.
  const { stderr, findings } = await crawl(t, `<style>
    body { background: #000; color: #fff }
    @keyframes arrive { from { opacity: 0.2 } }
    @keyframes turn { to { rotate: 1turn } }
  </style><main><h1>Board</h1>
    <p style="animation: arrive 3s steps(1, end)">Arriving row</p>
    <p style="opacity: 0.2">Faint row</p>
    <p style="animation: turn 1s linear infinite">Endless row</p></main>`);
  assert.equal(stderr, "");
  assert.deepEqual(findings().filter((f) => f.kind === "contrast").map((f) => f.detail.match(/"(.*)"/)?.[1]), ["Faint row"]);
});

test("a setup screen in place of the app stops the crawl instead of passing", { timeout: 60_000 }, async (t) => {
  const { code, stderr } = await crawl(t, `<div id="root"><h1>Already set up</h1><p>Someone has signed in to this instance, so setup is closed.</p></div>`);
  assert.equal(code, 1);
  assert.match(stderr, /nothing was measured: owner opened \/acme\/board and got "Already set up"/);
});
