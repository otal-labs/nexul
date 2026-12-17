// node --test e2e/crawl-gate.test.ts (from web/)
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { compare, keyOf, pagesReaching, routeFilter } from "./crawl-gate.ts";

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
