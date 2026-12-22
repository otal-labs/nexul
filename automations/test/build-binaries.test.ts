import { afterAll, expect, test } from "bun:test";
import { cpSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { DRY_RUN_ARG, type DryRunJob, type DryRunMessage } from "../src/dry-run.ts";

const pkg = join(import.meta.dir, "..");
const work = mkdtempSync(join(tmpdir(), "nexul-host-build-"));
afterAll(() => rmSync(work, { recursive: true, force: true }));

const os = process.platform === "win32" ? "windows" : process.platform;
const arch = process.arch === "x64" ? "amd64" : process.arch;
const suffix = `${os}-${arch}${os === "windows" ? ".exe" : ""}`;

// A release binary runs on a machine without the build's node_modules, so the build happens in a copy that is
// deleted before the binary starts.
test("the compiled host starts on a machine without the build's node_modules, and starts itself again for a dry run", async () => {
  for (const entry of ["build-binaries.ts", "package.json", "src", "node_modules"]) {
    cpSync(join(pkg, entry), join(work, entry), { recursive: true, dereference: true });
  }
  const build = Bun.spawnSync([process.execPath, "run", "build-binaries.ts", suffix], { cwd: work, stderr: "pipe" });
  expect(build.exitCode, build.stderr.toString()).toBe(0);
  rmSync(join(work, "node_modules"), { recursive: true, force: true });

  const binary = join(work, "dist", `nexul-automations-${suffix}`);
  const run = Bun.spawnSync([binary], { cwd: work, env: {}, stderr: "pipe" });

  expect(run.stderr.toString()).toContain("NEXUL_SERVER_URL is required");

  const end = await new Promise<DryRunMessage>((resolve) => {
    const child = Bun.spawn([binary, DRY_RUN_ARG], { cwd: work, env: {}, serialization: "json", ipc: resolve, onExit: () => resolve({ type: "log", line: "ended" }) });
    const code = `export default { subscriptions: [], getHandler: () => async (payload) => payload.ticket.title === "Broken login" };`;
    const job: DryRunJob = {
      id: "d1", token: "dat_dry_1", automation_id: "a1", workspace_id: "ws-1", code, topic: "ticket.created", sample: false, payload: { ticket: { title: "Broken login" } },
      config_values: {}, secret_names: [], server_url: "http://127.0.0.1:1", timeout_ms: 10_000, end_ms: 12_000, memory_mb: 512,
    };
    child.send(job);
  });
  expect(end).toEqual({ type: "end", outcome: "success", returned: "true" });
}, 120_000);
