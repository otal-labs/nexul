// The crawl as a CI gate: which findings it gates, the key a finding is remembered by in the baseline, and the routes a
// change reaches. Imported by crawl.ts; tested by crawl-gate.test.ts (node --test).
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, normalize } from "node:path";

// Measured from the settled page's geometry, styles and accessibility tree, so two runs on one build agree; timing,
// network and console findings are reported only.
export const GATED = new Set(["horizontal-scroll", "text-cut", "overlap", "tap-target", "contrast", "off-token-colour", "no-accessible-name", "no-focus-ring", "config"]);

// Ids, keys and numbers collapse to one pattern so a list of forty tickets is crawled once, not forty times.
const ID = /^([0-9a-f]{8}-[0-9a-f-]{27}|[0-9A-Za-z]{20,}|\d+|[A-Z][A-Z0-9]*-\d+|ses_.*)$/;
export const patternOf = (u: URL) =>
  u.pathname.split("/").map((s) => (ID.test(s) ? ":id" : s)).join("/") + [...u.searchParams.keys()].sort().map((k) => `?${k}`).join("");

// The element, not where it sits or how big it is, so a moved or re-ordered element keeps its line; digits go so a date or count in a label doesn't churn it.
const subject = (kind: string, detail: string) => {
  const digits = (s: string) => s.replace(/\d+/g, "#");
  if (kind === "off-token-colour") return detail.replace(/ on .*$/, "");
  if (kind === "tap-target") return digits(detail.replace(/^\d+x\d+ /, ""));
  if (kind === "text-cut") return digits(detail.replace(/^([xy]) \d+>\d+ /, "$1 "));
  if (kind === "contrast") return digits(detail.replace(/^.*? on rgb\([^)]*\) /, ""));
  if (kind === "horizontal-scroll") return "page";
  return digits(detail);
};

export interface Finding { role: string; config: string; url: string; kind: string; detail: string }
export const scopeOf = (role: string, config: string, url: string, base: string) => `${role} ${config} ${patternOf(new URL(url, base))}`;
export const keyOf = (f: Finding, base: string) => `${scopeOf(f.role, f.config, f.url, base)} ${f.kind} ${subject(f.kind, f.detail)}`;

// New keys fail; a baseline line whose page was crawled and no longer shows it fails too, so the baseline only shrinks.
export const compare = (baseline: string, current: Set<string>, visited: Set<string>) => {
  const lines = baseline.split("\n");
  const known = new Set(lines);
  const added = [...current].filter((k) => !known.has(k)).sort();
  const fixed = lines
    .map((k, i) => ({ line: i + 1, key: k }))
    .filter(({ key }) => key && !key.startsWith("#") && !current.has(key) && visited.has(key.split(" ").slice(0, 3).join(" ")));
  return { added, fixed };
};

// Which part of a crawl split in parts visits this role and configuration. The first configuration discovers the pages the
// others visit, so every part has it.
export const inPart = (role: number, config: number, configs: number, part: number, parts: number) =>
  config === 0 || (role * (configs - 1) + config - 1) % parts === part - 1;

// Router.tsx's route paths per page: the part before the first parameter, workspace-relative unless it starts with "/".
const ROUTE = /(?:path: "([^"]*)"|staticTabs\("([^"]+)"|(index: true))(?:(?!path:|staticTabs\(|element: <(?!\w+Page\b))[\s\S])*?<(\w+Page)\b/g;
export const routesOf = (router: string) => {
  const out = new Map<string, string[]>();
  for (const m of router.matchAll(ROUTE)) {
    const path = (m[1] ?? m[2] ?? "").split("/:")[0]!;
    out.set(m[4]!, [...(out.get(m[4]!) ?? []), path]);
  }
  return out;
};

// The pages whose import closure holds a changed file, or null when one is in the shell, outside the app or unknown: crawl everything.
export const pagesReaching = (changed: string[], repo: string): Set<string> | null => {
  const files: string[] = [];
  const walk = (d: string) => {
    for (const n of readdirSync(join(repo, d))) {
      const p = `${d}/${n}`;
      if (n === "node_modules") continue;
      if (statSync(join(repo, p)).isDirectory()) walk(p);
      else if (/\.tsx?$/.test(n) && !/\.test\.tsx?$/.test(n)) files.push(p);
    }
  };
  walk("web/src");
  walk("client-core");
  const known = new Set(files);
  const importers = new Map<string, string[]>();
  for (const f of files) {
    // The route tables import every page to route to it, which is not a page using another.
    if (f === "web/src/pageChunks.tsx" || f === "web/src/Router.tsx") continue;
    for (const [, spec] of readFileSync(join(repo, f), "utf8").matchAll(/(?:from|import)\s*\(?\s*"([^"]+)"/g)) {
      const base = spec!.startsWith("@/") ? `web/src/${spec!.slice(2)}`
        : spec!.startsWith("@nexul/client-core/") ? `client-core/${spec!.slice(19)}`
        : spec!.startsWith(".") ? normalize(join(dirname(f), spec!)) : null;
      const target = base && [base, `${base}.ts`, `${base}.tsx`, `${base}/index.ts`, `${base}/index.tsx`].find((c) => known.has(c));
      if (target) importers.set(target, [...(importers.get(target) ?? []), f]);
    }
  }
  const pages = new Set<string>();
  for (const c of changed) {
    if (!known.has(c)) return null;
    const seen = new Set([c]), queue = [c];
    while (queue.length) {
      const f = queue.shift()!;
      const page = /^web\/src\/pages\/(\w+Page)\.tsx$/.exec(f)?.[1];
      if (page) pages.add(page);
      const up = importers.get(f) ?? [];
      if (!up.length && !page) return null;
      for (const u of up) if (!seen.has(u)) { seen.add(u); queue.push(u); }
    }
  }
  return pages;
};

// Whether a crawled URL is one of the pages' routes; null pages, the error page, or only pages the router doesn't name (a
// page shown inside another, whose host the climb already added) selects every URL.
export const routeFilter = (pages: Set<string> | null, router: string, workspace: string) => {
  const routes = routesOf(router);
  const prefixes = [...(pages ?? [])].flatMap((p) => routes.get(p) ?? []);
  if (!pages || !prefixes.length || prefixes.includes("*")) return () => true;
  return (url: string) => {
    const path = new URL(url, "http://x").pathname;
    const rel = path === `/${workspace}` ? "" : path.startsWith(`/${workspace}/`) ? path.slice(workspace.length + 2) : null;
    return prefixes.some((p) => {
      const at = p.startsWith("/") ? path : rel;
      return at !== null && (at === p || at.startsWith(`${p}/`));
    });
  };
};
