import { afterAll, beforeEach, describe, expect, test } from "bun:test";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { DRY_RUN_ARG, dryRunner, runDryRun, type DryRunJob, type DryRunLimits, type DryRunMessage, type DryRunReport, type DryRunSpec } from "../src/dry-run.ts";
import { WorkspaceManagers } from "../src/managers.ts";
import { FakeResolver } from "./fake-resolver.ts";

const ticket = { id: "t1", project_id: "project-1", title: "Broken login", status: "open" };

// The instance answers reads of one ticket; whatever else arrives anywhere is a call a dry run let out.
const seen: string[] = [];
const instance = Bun.serve({
  port: 0,
  fetch: (req) => {
    const { pathname, search } = new URL(req.url);
    seen.push(`${req.method} ${pathname}${search} ${req.headers.get("authorization")}`);
    if (pathname === "/api/away") return Response.redirect(outside.url.href);
    return pathname === "/api/tickets/t1" ? Response.json(ticket) : Response.json({ message: "not found" }, { status: 404 });
  },
});
const escaped: string[] = [];
const outside = Bun.serve({
  port: 0,
  fetch: (req) => {
    escaped.push(`${req.method} ${req.url}`);
    return new Response("out");
  },
});
beforeEach(() => {
  seen.length = 0;
  escaped.length = 0;
});
afterAll(() => {
  void instance.stop(true);
  void outside.stop(true);
});

const limits: DryRunLimits = { timeoutMs: 10_000, graceMs: 2000, memoryMb: 512 };

// A version whose ticket.created handler has this body.
const handles = (body: string, imports = "") => `${imports}
export default { name: "probe", description: "", configSchema: {}, subscriptions: ["ticket.created"],
  getHandler: (topic) => topic === "ticket.created" ? async (payload, ctx) => { ${body} } : undefined };`;

const specOf = (code: string): DryRunSpec => ({
  id: "d1", token: "dat_dry_1", automation_id: "a1", workspace_id: "ws-1", code, topic: "ticket.created", sample: false, payload: { ticket }, config_values: {}, secret_names: ["API_KEY"],
});

const dryRun = (code: string, over: Partial<DryRunSpec & DryRunLimits> = {}) =>
  runDryRun(
    { ...specOf(code), ...over },
    instance.url.href.replace(/\/$/, ""),
    { ...limits, ...over },
  );

describe("a dry run's code", () => {
  test("that never lets go is ended, and what it did until then is kept", async () => {
    const report = await dryRun(handles(`ctx.log("before"); while (true) {}`), { timeoutMs: 300, graceMs: 700 });

    expect(report).toMatchObject({ outcome: "failure", error: "the code never let go and was ended after 1000ms" });
    expect(report.logs).toContain("before");
  });

  test("that waits past its timeout fails as a real run does", async () => {
    const report = await dryRun(handles(`await new Promise(() => {});`), { timeoutMs: 300 });

    expect(report).toMatchObject({ outcome: "failure", error: "handler timed out after 300ms" });
  });

  test("that keeps taking memory is ended at its limit, busy or not", async () => {
    const report = await dryRun(handles(`const all = []; while (true) all.push(new Uint8Array(1 << 20).fill(1));`), { memoryMb: 400 });

    expect(report).toMatchObject({ outcome: "failure", error: "the code was ended for using more than 400 MB of memory" });
  });

  test.each([
    ["process.exit(0); await new Promise(() => {});", "the code ended its process before the handler returned"],
    [`throw new Error("no such status");`, "no such status"],
    [`setTimeout(() => { throw new Error("stray"); }, 1); await new Promise(() => {});`, "stray"],
  ])("that ends itself early says why: %s", async (body, error) => {
    expect(await dryRun(handles(body))).toMatchObject({ outcome: "failure", error });
  });

  // Every one of these would otherwise be read in the host's own process, beside every other automation.
  test.each([
    "null",
    "7",
    `"end"`,
    `{ type: "call" }`,
    `{ type: "call", call: { kind: "api", method: 1, target: "/", made_up: true } }`,
    `{ type: "log", line: { length: 1 } }`,
    `{ type: "end", outcome: "won" }`,
  ])("that sends the host %s fails alone", async (message) => {
    const report = await dryRun(handles(`globalThis.postMessage(${message}); await new Promise(() => {});`));

    expect(report).toMatchObject({ outcome: "failure", error: "the code sent the host a message no dry run sends" });
  });

  test("that writes over the host's channel fails alone", async () => {
    const report = await dryRun(handles(`for (let fd = 3; fd < 20; fd++) try { fs.writeSync(fd, "not json\n{]"); } catch {} await new Promise(() => {});`, `import fs from "node:fs";`), { timeoutMs: 500 });

    expect(report.outcome).toBe("failure");
  });

  test("with no handler for the event names what it hears", async () => {
    const report = await dryRun(handles(""), { topic: "doc.created" });

    expect(report.error).toBe("this version has no handler for doc.created; it hears ticket.created");
  });

  test("reaches nothing outside through fetch, a socket or a program, however it names it", async () => {
    const imports = `
      import { connect } from "node:net"; import net from "net"; import tls from "node:tls"; import http, { request } from "node:http";
      import https from "https"; import http2 from "node:http2"; import { createSocket } from "node:dgram";
      import { exec, spawn } from "node:child_process"; import { Worker as Thread } from "node:worker_threads"; import * as bun from "bun";`;
    const url = outside.url.href;
    const at = `{ hostname: "127.0.0.1", port: ${outside.port} }`;
    const attempts: Record<string, string> = {
      "net.connect": `connect(${outside.port}, "127.0.0.1")`,
      "net.Socket.connect": `new net.Socket().connect(${outside.port}, "127.0.0.1")`,
      "tls.connect": `tls.connect(${outside.port})`,
      "http.request": `request("${url}", { headers: { "x-key": "hidden" } })`,
      "http.get": `http.get("${url}")`,
      "https.request": `https.request(${at})`,
      "http2.connect": `http2.connect("${url}")`,
      "dgram.createSocket": `createSocket("udp4")`,
      "child_process.exec": `exec("curl ${url}")`,
      "child_process.spawn": `spawn("curl", ["${url}"])`,
      "child_process.execSync": `(await import("node:child_process")).execSync("curl ${url}")`,
      "child_process.execFileSync": `process.getBuiltinModule("child_process").execFileSync("curl", ["${url}"])`,
      "worker_threads.Worker": `new Thread("fetch('${url}')", { eval: true })`,
      Worker: `new Worker("data:text/javascript,fetch('${url}')")`,
      WebSocket: `new WebSocket("${url.replace("http", "ws")}")`,
      "Bun.connect": `Bun.connect({ ...${at}, socket: {} })`,
      "Bun.spawnSync": `bun.spawnSync(["curl", "${url}"])`,
      "Bun.$": "bun.$`curl " + url + "`",
    };
    const tries = Object.entries(attempts).map(([name, code]) => `try { ${code}; ctx.log("ran ${name}"); } catch (e) { ctx.log(e.message); }`);
    const report = await dryRun(
      handles(`${tries.join("\n")}
        const answers = [await fetch("${url}hook", { method: "POST", body: "hi" }), await fetch(new Request("${url}req"))];
        await bun.fetch("${url}bun").then(() => ctx.log("ran bun.fetch"), (e) => ctx.log("bun.fetch " + e.code));
        ctx.log(JSON.stringify(await Promise.all(answers.map((a) => a.json()))));
        await ctx.api.request("GET", "/api/away").catch((e) => ctx.log("redirect " + e.status));
        return true;`, imports),
    );

    expect(escaped).toEqual([]);
    expect(report.logs).not.toContain("ran ");
    expect(report.outcome).toBe("success");
    const listed = report.calls.filter((c) => c.kind !== "api").map((c) => c.method);
    expect(listed).toEqual([...Object.keys(attempts), "POST", "GET"]);
    expect(report.calls.find((c) => c.method === "POST")).toEqual({ kind: "web", method: "POST", target: `${url}hook`, body: "hi", status: 200, made_up: true });
    expect(report.logs).toContain("[{},{}]");
    expect(report.logs).toContain("bun.fetch ConnectionRefused");
    expect(report.logs).toContain("redirect 302");
    expect(JSON.stringify(report.calls)).not.toContain("hidden");
  });

  test("reads the instance for real, sends it no write, and reads back what it made up", async () => {
    const report = await dryRun(
      handles(`
        const made = await ctx.api.request("POST", "/api/tickets", { title: "Follow up" });
        const back = await ctx.api.request("GET", "/api/tickets/" + made.id);
        const byKey = await ctx.api.request("GET", "/api/tickets/" + made.key);
        const links = await ctx.api.request("GET", "/api/tickets/" + made.id + "/links");
        const moved = await ctx.api.request("PATCH", "/api/tickets/t1/status", { status: "done" });
        const after = await ctx.api.request("GET", "/api/tickets/t1");
        const gone = await ctx.api.request("DELETE", "/api/tickets/t1");
        const missing = await ctx.api.request("GET", "/api/tickets/t1").catch((e) => e.status);
        const run = await ctx.runPlay("Fix with AI", "t1");
        const raw = await fetch("${instance.url.href}api/tickets/t1/labels", { method: "POST", headers: { Authorization: "Bearer dep_someone" }, body: "{}" });
        ctx.log("saw", { back, byKey, links, moved, after, gone, missing, run: run.state, raw: raw.status });
        return true;`),
    );

    expect(report.error).toBeUndefined();
    const saw = JSON.parse(report.logs) as Record<string, unknown>;
    const made = { title: "Follow up", id: "dry-run-1", key: "DRY-RUN-1" };
    expect(saw).toMatchObject({ back: made, byKey: made, links: [], moved: { ...ticket, status: "done" }, after: { ...ticket, status: "done" }, missing: 404, run: "queued", raw: 200 });
    expect(seen.filter((r) => !r.startsWith("GET "))).toEqual([]);
    expect(seen.every((r) => r.endsWith("Bearer dat_dry_1"))).toBe(true);
    expect(report.calls.every((c) => c.kind === "api" && c.made_up)).toBe(true);
  });

  test("a read answered by the instance is listed as real, with the status it got", async () => {
    const report = await dryRun(handles(`await ctx.api.request("GET", "/api/tickets/t1?full=1"); return payload.ticket.title;`));

    expect(report.calls).toEqual([{ kind: "api", method: "GET", target: "/api/tickets/t1?full=1", status: 200, made_up: false }]);
    expect(report).toMatchObject({ outcome: "failure", returned: "Broken login" });
  });

  test("gets no secret's value and nothing of the host's environment", async () => {
    process.env.NEXUL_CREDENTIAL_FILE = "/var/lib/acme/credential.json";
    try {
      const report = await dryRun(handles(`console.log(ctx.secrets.API_KEY, typeof ctx.secrets.OTHER, Object.keys(process.env)); return true;`), { sample: true });

      expect(report.logs).toContain("[secret API_KEY] undefined");
      expect(report.logs).not.toContain("NEXUL_");
    } finally {
      delete process.env.NEXUL_CREDENTIAL_FILE;
    }
  });
});

// Starts the process itself, as the host does, and answers once it is gone.
const startChild = (job: Partial<DryRunJob>) => {
  const child = Bun.spawn([process.execPath, fileURLToPath(new URL("../src/main.ts", import.meta.url)), DRY_RUN_ARG], { cwd: mkdtempSync(join(tmpdir(), "nexul-dry-run-test-")), stdio: ["ignore", "ignore", "ignore"], serialization: "json", ipc: (m: DryRunMessage) => started(m) });
  let started: (m: DryRunMessage) => void = () => {};
  const running = new Promise<DryRunMessage>((resolve) => (started = resolve));
  child.send({ ...specOf(handles(`ctx.log("up"); while (true) {}`)), server_url: "http://127.0.0.1:1", timeout_ms: 60_000, end_ms: 60_000, memory_mb: 512, ...job });
  return { child, running };
};

describe("a dry run's process", () => {
  test("ends with the host, though its code never lets go", async () => {
    const { child, running } = startChild({});
    await running;

    child.disconnect();

    await child.exited;
    expect(child.signalCode).toBe("SIGKILL");
  });

  test("ends itself a while after a host that is stuck should have", async () => {
    const { child } = startChild({ end_ms: -4500 });

    await child.exited;
    expect(child.signalCode).toBe("SIGKILL");
  });
});

describe("dryRunner", () => {
  test("runs no code of a workspace the host's 1Password token is not for, and reports that", async () => {
    // The host holds the token from its start; the server learns of it from a later report.
    const managers = new WorkspaceManagers(new Map([["ws-other", "ops_1"]]), () => new FakeResolver("op", {}));
    const reported = new Promise<[string, DryRunReport]>((resolve) => {
      const runner = dryRunner(instance.url.href, limits, (ws) => managers.serves(ws), async (id, report) => resolve([id, report]));
      runner.start([specOf(handles(`await ctx.api.request("GET", "/api/tickets/t1"); return true;`))]);
    });

    const [id, report] = await reported;

    expect(id).toBe("d1");
    expect(report).toMatchObject({ outcome: "failure", error: expect.stringContaining("another workspace"), calls: [] });
    expect(seen).toEqual([]);
  });
});
