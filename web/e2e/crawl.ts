// Visits every route of the web app as two people at several widths and fails on what a person would meet:
// errors, failed or repeated requests, sideways scroll, cut or covered controls, unnamed controls, missing focus,
// low contrast, off-token colours, layout shift, blank pages, small touch targets, slow first useful paint.
//
//   NEXUL_BASE_URL=http://localhost:8080 OWNER_TOKEN=ses_… MEMBER_TOKEN=ses_… bun e2e/crawl.ts [--only owner] [--configs 1440,touch] [--urls /a,/b]
//   NEXUL_BASE_URL=… NEXUL_E2E_DB=…/nexul.db node e2e/crawl.ts --baseline e2e/crawl-baseline.txt [--changed <file listing changed paths>] [--part 1/3]
//
// Writes crawl-report.json and crawl-keys.txt into CRAWL_OUT (default .crawl/) and prints the count per kind; exits 1 on
// any finding, or with --baseline (the CI gate, scripts/ci.sh crawl) only on a gated finding the baseline lacks or a
// baseline line the crawled pages no longer show. --changed crawls only the routes whose pages import a changed file.
// --part crawls one share of the roles and configurations, so CI runs the shares side by side.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { chromium, type Browser, type BrowserContext, type Page } from "playwright";

import { compare, GATED, inPart, keyOf, pagesReaching, patternOf, routeFilter, scopeOf, type Finding } from "./crawl-gate.ts";

const BASE = process.env.NEXUL_BASE_URL ?? "http://localhost:8080";
const OUT = process.env.CRAWL_OUT ?? ".crawl";
const PER_PATTERN = Number(process.env.CRAWL_PER_PATTERN ?? 1);
const MAX_URLS = Number(process.env.CRAWL_MAX_URLS ?? 400);
const CONC = Number(process.env.CRAWL_CONCURRENCY ?? 5);
const args = process.argv.slice(2);
const argOf = (name: string) => (args.includes(name) ? args[args.indexOf(name) + 1] : undefined);
const REPO = new URL("../../", import.meta.url).pathname;

// The CI gate starts from the e2e seed on a fresh database instead of a running instance's sessions (node only: node:sqlite).
if (!process.env.OWNER_TOKEN && process.env.NEXUL_E2E_DB) {
  const [{ seed }, h] = await Promise.all([import("./setup/global.ts"), import("./helpers.ts")]);
  await seed();
  process.env.OWNER_TOKEN = h.mintToken();
  process.env.MEMBER_TOKEN = h.mintToken(h.E2E_UID_2);
}

interface Config { name: string; width: number; touch?: boolean; light?: boolean }
const CONFIGS: Config[] = [
  { name: "1440", width: 1440 },
  { name: "1024", width: 1024 },
  { name: "768", width: 768 },
  { name: "touch", width: 768, touch: true },
  { name: "1024touch", width: 1024, touch: true },
  { name: "light", width: 768, light: true },
  { name: "light1440", width: 1440, light: true },
].filter((c) => !argOf("--configs") || argOf("--configs")!.split(",").includes(c.name));
const ROLES = [
  { name: "owner", token: process.env.OWNER_TOKEN },
  { name: "member", token: process.env.MEMBER_TOKEN },
].filter((r) => r.token && (!argOf("--only") || argOf("--only") === r.name));

const [part, parts] = (argOf("--part") ?? "1/1").split("/").map(Number) as [number, number];
const configsOf = (role: number) => CONFIGS.filter((_, c) => inPart(role, c, CONFIGS.length, part, parts));

const findings: Finding[] = [];
const timings: { role: string; config: string; url: string; fup: number | null; requests: number }[] = [];

// Runs before the app: records layout shifts and the moment the main region first shows real content.
const initScript = () => {
  const w = window as unknown as Record<string, unknown>;
  w.__shifts = [] as { value: number; at: number; nodes: string[] }[];
  new PerformanceObserver((list) => {
    for (const e of list.getEntries() as unknown as { value: number; hadRecentInput: boolean; startTime: number; sources?: { node?: Node }[] }[]) {
      if (e.hadRecentInput) continue;
      const nodes = (e.sources ?? []).map((s) => {
        const el = s.node as Element | undefined;
        return el?.nodeType === 1 ? `${el.tagName.toLowerCase()}.${String(el.className).split(" ").slice(0, 3).join(".")}` : "#text";
      });
      (w.__shifts as unknown[]).push({ value: e.value, at: e.startTime, nodes });
    }
  }).observe({ type: "layout-shift", buffered: true });
  w.__fup = null;
  const check = () => {
    if (w.__fup !== null) return;
    const main = document.querySelector("main") ?? document.getElementById("root");
    if (!main) return;
    const busy = main.querySelector('[class*="animate-[spin"], .animate-pulse, [aria-busy="true"]');
    if (!busy && (main as HTMLElement).innerText.trim().length > 20) w.__fup = performance.now();
  };
  new MutationObserver(check).observe(document, { subtree: true, childList: true, characterData: true });
};

// Everything measured on a settled page, in the page.
const audit = async (o: { touch: boolean }) => {
  // A fade caught midway reads as a contrast the page never rests at; endless and scroll-driven animations are not waited for.
  const moving = () => document.getAnimations().filter((a) => a.playState === "running" && a.timeline instanceof DocumentTimeline && Number.isFinite(a.effect?.getComputedTiming().endTime));
  const until = performance.now() + 3000;
  for (let left = moving(); left.length && performance.now() < until; left = moving())
    await Promise.race([Promise.allSettled(left.map((a) => a.finished)), new Promise((r) => setTimeout(r, until - performance.now()))]);

  const out: { kind: string; detail: string }[] = [];
  const add = (kind: string, detail: string) => out.length < 400 && out.push({ kind, detail });
  const path = (el: Element) => {
    const parts: string[] = [];
    for (let e: Element | null = el; e && e !== document.body && parts.length < 4; e = e.parentElement) {
      const label = e.getAttribute("aria-label") ?? e.getAttribute("data-slot") ?? e.id;
      parts.unshift(e.tagName.toLowerCase() + (label ? `[${label.slice(0, 30)}]` : ""));
    }
    const text = ((el as HTMLElement).innerText ?? "").trim().replace(/\s+/g, " ").slice(0, 40);
    return parts.join(">") + (text ? ` "${text}"` : "");
  };
  const visible = (el: Element) => {
    const r = el.getBoundingClientRect();
    if (r.width <= 1 || r.height <= 1) return false;
    const s = getComputedStyle(el);
    if (s.visibility === "hidden" || s.display === "none" || el.closest("[inert],[aria-hidden=true]")) return false;
    let op = 1;
    for (let e: Element | null = el; e; e = e.parentElement) op *= Number(getComputedStyle(e).opacity);
    return op > 0.05;
  };
  const se = document.scrollingElement!;
  if (se.scrollWidth > se.clientWidth + 1) add("horizontal-scroll", `page ${se.scrollWidth} > ${se.clientWidth}`);

  // Colours: every token on :root, resolved to sRGB through a canvas so oklch and color-mix compare as numbers.
  const cv = document.createElement("canvas");
  cv.width = cv.height = 1;
  const cx = cv.getContext("2d", { willReadFrequently: true })!;
  const rgba = (c: string): [number, number, number, number] | null => {
    if (!c || c === "transparent" || c.startsWith("rgba(0, 0, 0, 0)")) return [0, 0, 0, 0];
    cx.clearRect(0, 0, 1, 1);
    cx.fillStyle = "#010203";
    cx.fillStyle = c;
    if (cx.fillStyle === "#010203" && !c.includes("1, 2, 3")) return null;
    cx.fillRect(0, 0, 1, 1);
    const d = cx.getImageData(0, 0, 1, 1).data;
    return [d[0], d[1], d[2], d[3] / 255];
  };
  const tokens: [number, number, number][] = [];
  const probe = document.createElement("div");
  document.body.appendChild(probe);
  for (const sheet of [...document.styleSheets]) {
    let rules: CSSRuleList;
    try { rules = sheet.cssRules; } catch { continue; }
    const walk = (rs: CSSRuleList) => {
      for (const r of [...rs]) {
        if ("cssRules" in r && (r as CSSGroupingRule).cssRules) walk((r as CSSGroupingRule).cssRules);
        const st = (r as CSSStyleRule).style;
        if (!st) continue;
        for (let i = 0; i < st.length; i++) {
          const n = st[i];
          if (!n.startsWith("--")) continue;
          probe.style.color = `var(${n})`;
          const v = rgba(getComputedStyle(probe).color);
          if (v && v[3] > 0) tokens.push([v[0], v[1], v[2]]);
        }
      }
    };
    walk(rules);
  }
  probe.remove();
  tokens.push([255, 255, 255], [0, 0, 0]);
  const isToken = (c: [number, number, number, number]) => c[3] === 0 || tokens.some((t) => Math.abs(t[0] - c[0]) + Math.abs(t[1] - c[1]) + Math.abs(t[2] - c[2]) <= 6);

  const lum = ([r, g, b]: number[]) => {
    const f = (v: number) => ((v /= 255) <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
  };
  const over = (top: number[], bot: number[]) => [0, 1, 2].map((i) => top[i] * top[3] + bot[i] * (1 - top[3]));
  // The background a text sits on: every ancestor's fill composited from the canvas up; null where an image or gradient decides it.
  const bgOf = (el: Element): number[] | null => {
    const chain: Element[] = [];
    for (let e: Element | null = el; e; e = e.parentElement) chain.unshift(e);
    let bg = rgba(getComputedStyle(document.documentElement).backgroundColor) ?? [0, 0, 0, 1];
    if (bg[3] === 0) bg = rgba(getComputedStyle(document.body).backgroundColor) ?? [255, 255, 255, 1];
    let acc = bg[3] === 0 ? [255, 255, 255] : bg.slice(0, 3);
    for (const e of chain) {
      const s = getComputedStyle(e);
      if (s.backgroundImage !== "none" && !s.backgroundImage.startsWith("url(")) return null;
      const c = rgba(s.backgroundColor);
      if (c && c[3] > 0) acc = over(c, acc);
    }
    return acc;
  };

  const seenColour = new Set<string>();
  const all = [...document.body.querySelectorAll("*")].slice(0, 6000);
  for (const el of all) {
    if (!visible(el) || el.closest("svg") && el.tagName.toLowerCase() !== "svg") continue;
    const s = getComputedStyle(el);
    // Off-token colours: text, fill and drawn borders.
    if (el.closest('[data-slot*="avatar"]')) continue;
    const used: [string, string][] = [["color", s.color], ["background", s.backgroundColor]];
    if (parseFloat(s.borderTopWidth) > 0 && s.borderTopStyle !== "none") used.push(["border", s.borderTopColor]);
    for (const [what, c] of used) {
      // A face without a photo: client-core/avatarFill's fixed lightness and chroma at one of twelve hues.
      if (seenColour.has(what + c) || /^oklch\(0\.5 0\.11 [\d.]+\)$/.test(c)) continue;
      const v = rgba(c.replace(/ \/ [\d.]+\)$/, ")").replace(/^rgba\((.*), [\d.]+\)$/, "rgb($1)"));
      if (v && !isToken(v)) { seenColour.add(what + c); add("off-token-colour", `${what} ${c} on ${path(el)}`); }
    }
    // Text: contrast and clipping, on elements that hold text themselves.
    const ownText = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent!.trim());
    if (!ownText) continue;
    const disabled = el.closest("[disabled],[aria-disabled=true],[data-disabled]");
    const fg = rgba(s.color);
    const bg = bgOf(el);
    if (fg && bg && !disabled && !el.closest("[data-slot=avatar],canvas,video,.excalidraw,[data-whiteboard]")) {
      let op = 1;
      for (let e: Element | null = el; e; e = e.parentElement) op *= Number(getComputedStyle(e).opacity);
      const f = over([...fg.slice(0, 3), fg[3] * op], bg);
      const L1 = lum(f), L2 = lum(bg);
      const ratio = (Math.max(L1, L2) + 0.05) / (Math.min(L1, L2) + 0.05);
      const size = parseFloat(s.fontSize), bold = Number(s.fontWeight) >= 700;
      const need = size >= 24 || (bold && size >= 18.66) ? 3 : 4.5;
      if (ratio < need - 0.05) add("contrast", `${ratio.toFixed(2)} < ${need} ${s.color} on rgb(${bg.map(Math.round)}) ${path(el)}`);
    }
    const clips = (v: string) => v === "hidden" || v === "clip";
    if (clips(s.overflowX) && el.scrollWidth > el.clientWidth + 1 && s.textOverflow !== "ellipsis")
      add("text-cut", `x ${el.scrollWidth}>${el.clientWidth} ${path(el)}`);
    if (clips(s.overflowY) && el.scrollHeight > el.clientHeight + 2 && s.webkitLineClamp === "none" && !s.display.includes("box"))
      add("text-cut", `y ${el.scrollHeight}>${el.clientHeight} ${path(el)}`);
  }

  // Controls: covered by something else, named, big enough to tap.
  const CTL = 'button, a[href], input:not([type=hidden]), select, textarea, [role=button], [role=tab], [role=checkbox], [role=switch], [role=menuitem], [role=combobox], [role=option], [tabindex]:not([tabindex="-1"])';
  for (const el of document.querySelectorAll<HTMLElement>(CTL)) {
    if (!visible(el)) continue;
    const r = el.getBoundingClientRect();
    if (r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) continue;
    // Scrolled out of its own scroller: not on screen, so neither covered nor tappable.
    let clipped = false;
    for (let a = el.parentElement; a; a = a.parentElement) {
      const sa = getComputedStyle(a);
      if (sa.overflowY === "visible" && sa.overflowX === "visible") continue;
      const ar = a.getBoundingClientRect();
      // Strict, so a centre on a folded box's zero-height edge is out rather than hit-tested against whatever borders it.
      if (r.top + r.height / 2 <= ar.top || r.top + r.height / 2 >= ar.bottom || r.left + r.width / 2 <= ar.left || r.left + r.width / 2 >= ar.right) clipped = true;
    }
    if (clipped) continue;
    const cxp = Math.min(Math.max(r.left + r.width / 2, 0), innerWidth - 1), cyp = Math.min(Math.max(r.top + r.height / 2, 0), innerHeight - 1);
    const hit = document.elementFromPoint(cxp, cyp);
    if (hit && !el.contains(hit) && !hit.contains(el) && !(el as HTMLInputElement).labels?.length && getComputedStyle(hit).pointerEvents !== "none") {
      const fixedOverlay = (() => { for (let a: Element | null = hit; a; a = a.parentElement) if (getComputedStyle(a).position === "fixed" && !a.contains(el)) return true; return false; })();
      if (!fixedOverlay) add("overlap", `${path(el)} covered by ${path(hit)}`);
    }
    if (o.touch && !(el as HTMLButtonElement).disabled && !(el.tagName === "A" && getComputedStyle(el).display === "inline")) {
      // design-mode's touch probe: 21.5px out from the centre in four directions must still land on the control.
      const own = (h: Element | null) => !!h && (el.contains(h) || [...((el as HTMLInputElement).labels ?? [])].some((l) => l.contains(h)));
      // A probe past the window's edge lands on nothing: the fold cuts the control, a scroll away, not its size.
      const offScreen = (x: number, y: number) => x < 0 || y < 0 || x >= innerWidth || y >= innerHeight;
      const ok = [[0, -21.5], [0, 21.5], [-21.5, 0], [21.5, 0]].every(([dx, dy]) => offScreen(cxp + dx, cyp + dy) || own(document.elementFromPoint(cxp + dx, cyp + dy)));
      if (!ok) add("tap-target", `${Math.round(r.width)}x${Math.round(r.height)} ${path(el)}`);
    }
  }

  // Blank: a signed-in page whose main region shows nothing at all.
  const main = document.querySelector("main");
  if (main && main.innerText.trim().length < 3 && !main.querySelector("svg,img,canvas,iframe,video"))
    add("blank", "main region is empty");
  return out;
};

// The heading of the screen shown in place of the page asked for: setup (drawn without the app's main region), sign-in or a first-login wizard.
const outsideApp = (asked: string) => {
  const heading = document.querySelector("h1")?.innerText ?? null;
  const turnedAway = location.pathname !== asked && /^\/(login|wizard\/(onboarding\/owner|welcome))$/.test(location.pathname);
  if (turnedAway) return heading ?? location.pathname;
  return document.querySelector("main") ? null : heading;
};

const focusAudit = async (page: Page) => {
  const out: string[] = [];
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press("Tab");
    const r = await page.evaluate(() => {
      const el = document.activeElement as HTMLElement | null;
      if (!el || el === document.body) return null;
      const s = getComputedStyle(el);
      const ok =
        (s.outlineStyle !== "none" && parseFloat(s.outlineWidth) > 0) ||
        el.matches(".quiet-focus, [role=menuitem], [role=option], [contenteditable=true], .cm-content, .ProseMirror") ||
        s.boxShadow !== "none";
      const label = el.getAttribute("aria-label") ?? (el.innerText ?? "").trim().slice(0, 30);
      return ok ? "" : `${el.tagName.toLowerCase()}${el.getAttribute("role") ? `[role=${el.getAttribute("role")}]` : ""} "${label}"`;
    });
    if (r === null) break;
    if (r) out.push(r);
  }
  return [...new Set(out)];
};

// Unnamed controls, from the browser's own accessibility tree.
const nameAudit = async (page: Page) => {
  const cdp = await page.context().newCDPSession(page);
  const { nodes } = (await cdp.send("Accessibility.getFullAXTree")) as { nodes: { ignored: boolean; role?: { value: string }; name?: { value: string }; backendDOMNodeId?: number }[] };
  const roles = new Set(["button", "link", "textbox", "combobox", "checkbox", "switch", "tab", "menuitem", "slider", "radio", "searchbox", "spinbutton", "listbox"]);
  const out: string[] = [];
  for (const n of nodes) {
    if (n.ignored || !roles.has(n.role?.value ?? "") || (n.name?.value ?? "").trim()) continue;
    let desc = n.role!.value;
    if (n.backendDOMNodeId) {
      const { object } = (await cdp.send("DOM.resolveNode", { backendNodeId: n.backendDOMNodeId })) as { object: { objectId: string } };
      const res = (await cdp.send("Runtime.callFunctionOn", {
        objectId: object.objectId,
        functionDeclaration: "function(){const p=[];for(let e=this;e&&p.length<4;e=e.parentElement)p.unshift(e.tagName.toLowerCase()+(e.getAttribute('data-slot')?'['+e.getAttribute('data-slot')+']':''));return p.join('>')}",
        returnByValue: true,
      })) as { result: { value: string } };
      desc += ` ${res.result.value}`;
    }
    out.push(desc);
  }
  await cdp.detach();
  return [...new Set(out)];
};

const newContext = async (browser: Browser, token: string, cfg: Config) => {
  const ctx = await browser.newContext({
    baseURL: BASE,
    viewport: { width: cfg.width, height: 900 },
    hasTouch: !!cfg.touch,
    isMobile: !!cfg.touch,
    colorScheme: cfg.light ? "light" : "dark",
  });
  await ctx.addInitScript(
    ({ token, light }) => {
      localStorage.setItem("session", JSON.stringify({ state: { token, isLoggedIn: true }, version: 0 }));
      if (light) {
        const cur = JSON.parse(localStorage.getItem("theme") ?? '{"state":{},"version":0}');
        cur.state = { ...cur.state, theme: "light", appearanceMode: "light" };
        localStorage.setItem("theme", JSON.stringify(cur));
      }
    },
    { token, light: !!cfg.light },
  );
  await ctx.addInitScript(initScript);
  return ctx;
};

// Waits until no API request has been in flight for 600ms (the WebSocket never lets networkidle settle).
const settle = async (page: Page, inflight: () => number, cap = 12_000) => {
  const start = Date.now();
  let quietSince = Date.now();
  while (Date.now() - start < cap) {
    await page.waitForTimeout(100);
    if (inflight() > 0) quietSince = Date.now();
    else if (Date.now() - quietSince > 600) return;
  }
};

const visit = async (ctx: BrowserContext, role: string, cfg: Config, url: string, discover: boolean) => {
  const page = await ctx.newPage();
  const rec = (kind: string, detail: string) => findings.push({ role, config: cfg.name, url, kind, detail });
  const counts = new Map<string, number>();
  let inflight = 0, total = 0;
  page.on("console", (m) => {
    if (m.type() === "error" || m.type() === "warning") rec(`console-${m.type()}`, m.text().slice(0, 300));
  });
  page.on("pageerror", (e) => rec("uncaught", e.message.slice(0, 300)));
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (!["fetch", "xhr"].includes(r.resourceType())) {
      if (/DrawingCanvas|excalidraw/i.test(u.pathname)) rec("whiteboard-loaded", u.pathname);
      return;
    }
    inflight++; total++;
    const key = `${r.method()} ${u.pathname}${u.search}`;
    counts.set(key, (counts.get(key) ?? 0) + 1);
  });
  const done = (r: { resourceType(): string }) => ["fetch", "xhr"].includes(r.resourceType()) && inflight--;
  page.on("requestfinished", done);
  page.on("requestfailed", (r) => {
    done(r);
    // Avatars fall back to a gradient when GitHub has no picture for a login.
    if (!/ERR_ABORTED/.test(r.failure()?.errorText ?? "") && !/^https:\/\/github\.com\/.*\.png/.test(r.url())) rec("request-failed", `${r.method()} ${r.url().replace(BASE, "")} ${r.failure()?.errorText}`);
  });
  page.on("response", (r) => {
    if (r.status() >= 400) rec(`http-${r.status()}`, `${r.request().method()} ${r.url().replace(BASE, "")}`);
  });
  let links: string[] = [], outside: string | null = null;
  try {
    await page.goto(url, { waitUntil: "load", timeout: 30_000 });
    await settle(page, () => inflight);
    await page.waitForTimeout(800);
    outside = await page.evaluate(outsideApp, new URL(url, BASE).pathname);
    for (const [k, n] of counts) if (n > 1) rec("repeated-request", `${n}x ${k}`);
    const st = (await page.evaluate(() => {
      const w = window as unknown as { __fup: number | null; __shifts: { value: number; nodes: string[] }[] };
      return { fup: w.__fup, shifts: w.__shifts, coarse: matchMedia("(pointer: coarse)").matches, dark: document.documentElement.classList.contains("dark"), href: location.pathname + location.search };
    }));
    if (cfg.touch && !st.coarse) rec("config", "pointer is not coarse in the touch context");
    if (cfg.light && st.dark) rec("config", "dark class still on <html> in light mode");
    if (st.href !== new URL(url, BASE).pathname + new URL(url, BASE).search) rec("info-redirect", `to ${st.href}`);
    const cls = st.shifts.reduce((a, s) => a + s.value, 0);
    if (cls > 0.02) rec("layout-shift", `${cls.toFixed(3)} from ${[...new Set(st.shifts.flatMap((s) => s.nodes))].slice(0, 4).join(", ")}`);
    timings.push({ role, config: cfg.name, url, fup: st.fup === null ? null : Math.round(st.fup), requests: total });
    if (st.fup === null) rec("no-useful-paint", "main never showed content without a loader");
    for (const f of await page.evaluate(audit, { touch: !!cfg.touch })) rec(f.kind, f.detail);
    for (const n of await nameAudit(page)) rec("no-accessible-name", n);
    if (!cfg.touch) for (const f of await focusAudit(page)) rec("no-focus-ring", f);
    if (discover) {
      links = await page.evaluate(() => [...document.querySelectorAll("a[href]")].map((a) => (a as HTMLAnchorElement).href));
    }
  } catch (e) {
    rec("visit-error", String(e).slice(0, 200));
  }
  await page.close();
  // Not a finding: every page would show this same screen, and its few elements pass every check.
  if (outside !== null) throw new Error(`crawl stopped, nothing was measured: ${role} opened ${url} and got "${outside}" instead of the app. The instance must be past setup and the ${role} token signed in and onboarded.`);
  return links;
};

const run = async () => {
  mkdirSync(OUT, { recursive: true });
  const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH, args: ["--hide-scrollbars=false"] });
  const ws = await (await fetch(`${BASE}/api/workspaces`, { headers: { Authorization: `Bearer ${ROLES[0].token}` } })).json() as { slug: string }[];
  const slug = argOf("--workspace") ?? ws[0].slug;
  const seeds = [
    "", "inbox", "calendar", "chat", "topology", "docs", "memories", "releases", "board", "runners", "agent", "automations",
    "automations/hosts", "automations/secrets", "access", "access/roles", "access/channels", "catalog", "configuration",
    "wizard/project/repo",
  ].map((p) => `/${slug}${p ? `/${p}` : ""}`).concat(["/settings", "/"]);

  const urlsByRole = new Map<string, string[]>();
  const given = argOf("--urls")?.split(",");
  const changed = argOf("--changed");
  const select = changed
    ? routeFilter(pagesReaching(readFileSync(changed, "utf8").split("\n").filter(Boolean), REPO), readFileSync(`${REPO}web/src/Router.tsx`, "utf8"), slug)
    : () => true;
  // Discovery: follow every in-app link from the seeds, one page per pattern.
  await Promise.all(ROLES.map(async (role) => {
    if (given) return void urlsByRole.set(role.name, given);
    const ctx = await newContext(browser, role.token!, CONFIGS[0]);
    const seen = new Map<string, number>(), queue = [...seeds], urls: string[] = [];
    while (queue.length && urls.length < MAX_URLS) {
      const batch = queue.splice(0, CONC).filter((u) => {
        const p = patternOf(new URL(u, BASE));
        if ((seen.get(p) ?? 0) >= PER_PATTERN) return false;
        seen.set(p, (seen.get(p) ?? 0) + 1);
        return true;
      });
      const found = await Promise.all(batch.map(async (u) => { urls.push(u); return visit(ctx, role.name, CONFIGS[0], u, true); }));
      for (const href of found.flat()) {
        const u = new URL(href);
        if (u.origin !== new URL(BASE).origin || /^\/(auth|api|login|book|oauth)/.test(u.pathname) || u.pathname.endsWith("/logout")) continue;
        const rel = u.pathname + u.search;
        if (!seen.has(patternOf(u)) && !queue.includes(rel)) queue.push(rel);
      }
      process.stdout.write(`\r${role.name} discovered ${urls.length}, queued ${queue.length}   `);
    }
    urlsByRole.set(role.name, urls);
    await ctx.close();
  }));
  process.stdout.write("\n");
  // The remaining configurations visit what discovery found. Each lane takes its next page from whoever has the most left:
  // an owner sees three times a member's pages, and with a lane to each the member's stood idle for half the crawl.
  const rest = await Promise.all(ROLES.flatMap((role, r) => configsOf(r).slice(given ? 0 : 1).map(async (cfg) =>
    ({ role, cfg, ctx: await newContext(browser, role.token!, cfg), urls: urlsByRole.get(role.name)!.filter(select) }))));
  const lane = async () => {
    for (;;) {
      const most = rest.reduce((a, b) => (b.urls.length > a.urls.length ? b : a));
      const url = most.urls.shift();
      if (url === undefined) return;
      await visit(most.ctx, most.role.name, most.cfg, url, false);
    }
  };
  await Promise.all(rest.slice(0, CONFIGS.length - (given ? 0 : 1)).map(lane));
  await browser.close();
  writeFileSync(`${OUT}/crawl-report.json`, JSON.stringify({ urlsByRole: Object.fromEntries(urlsByRole), findings, timings }, null, 1));
  const byKind = new Map<string, number>();
  for (const f of findings) byKind.set(f.kind, (byKind.get(f.kind) ?? 0) + 1);
  for (const [k, n] of [...byKind].sort((a, b) => b[1] - a[1])) process.stdout.write(`${n}\t${k}${GATED.has(k) ? "" : " (reported, not gated)"}\n`);
  const crawled = [...urlsByRole.values()].reduce((a, u) => a + u.filter(select).length, 0);
  process.stdout.write(`visited ${crawled} urls x ${CONFIGS.length} configs, part ${part} of ${parts}; ${findings.length} findings\n`);
  const kinds = (pick: (c: Config) => string) => [...new Set(CONFIGS.map(pick))].join(", ");
  process.stdout.write(`Checked at: ${kinds((c) => String(c.width))} · ${kinds((c) => (c.light ? "light" : "dark"))} · ${kinds((c) => (c.touch ? "touch" : "mouse"))}\n`);

  const keys = new Set(findings.filter((f) => GATED.has(f.kind) && select(f.url)).map((f) => keyOf(f, BASE)));
  writeFileSync(`${OUT}/crawl-keys.txt`, [...keys].sort().join("\n") + "\n");
  const baseline = argOf("--baseline");
  if (!baseline) return void (process.exitCode = findings.length ? 1 : 0);
  // A page that failed to load shows none of its findings, which is no proof they were fixed.
  const broken = new Set(findings.filter((f) => f.kind === "visit-error").map((f) => scopeOf(f.role, f.config, f.url, BASE)));
  const visited = new Set(ROLES.flatMap((r, i) => configsOf(i).flatMap((c) => urlsByRole.get(r.name)!.filter(select).map((u) => scopeOf(r.name, c.name, u, BASE)))).filter((s) => !broken.has(s)));
  const { added, fixed } = compare(existsSync(baseline) ? readFileSync(baseline, "utf8") : "", keys, visited);
  if (added.length) {
    process.stdout.write(`\ncrawl gate: ${added.length} new finding(s). Fix each (design tokens, 44px touch targets, a name on every control); the baseline takes no new lines:\n`);
    for (const k of added) process.stdout.write(`  ${k}\n`);
  }
  if (fixed.length) {
    process.stdout.write(`\ncrawl gate: ${fixed.length} baseline line(s) no longer found. Delete them from ${baseline}:\n`);
    for (const f of fixed) process.stdout.write(`  line ${f.line}: ${f.key}\n`);
  }
  if (!added.length && !fixed.length) process.stdout.write(`crawl gate: ${keys.size} gated findings, all in ${baseline}\n`);
  process.exitCode = added.length || fixed.length ? 1 : 0;
};

await run();
