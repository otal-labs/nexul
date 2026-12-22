import type { AutomationTarget, AutomationsApi, ManagerReport } from "./automations-api.ts";
import { log } from "./log.ts";
import { failed, type ManagerState, type ResolveResult, type Resolver } from "./resolver.ts";

export type OpenResolver = (token: string) => Resolver;

const CHECK_TIMEOUT_MS = 30_000;
const RETRY_BASE_MS = 5_000;
const RETRY_MAX_MS = 5 * 60_000;

export interface ManagerTimers {
  delay: (ms: number) => Promise<void>;
  random: () => number;
}

const realTimers: ManagerTimers = {
  delay: (ms) => new Promise((resolve) => void setTimeout(resolve, ms).unref()),
  random: Math.random,
};

// The secrets managers this host holds a token for, by workspace id. Each token's client is opened in the background at
// start and kept; an unreachable one is tried again with backoff, a rejected token is final. The supervisor alone holds
// the tokens, and a worker thread never sees one (ADR 0182).
export class WorkspaceManagers {
  private readonly resolvers = new Map<string, Resolver>();
  private readonly states = new Map<string, ManagerState>();
  private lastReported: string | undefined;
  private readonly refused = new Set<string>();

  constructor(
    private readonly tokens: Map<string, string>,
    private readonly open: OpenResolver,
    private readonly timers: ManagerTimers = realTimers,
  ) {}

  // Starts one check per token without waiting for any: polling must not wait on a manager that hangs. A failed token
  // is a state, never a thrown error.
  start(): void {
    for (const [workspace, token] of this.tokens) {
      const resolver = this.open(token);
      this.resolvers.set(workspace, resolver);
      void this.settle(workspace, resolver);
    }
  }

  private async settle(workspace: string, resolver: Resolver): Promise<void> {
    for (let attempt = 0; ; attempt++) {
      const state = await this.check(resolver);
      if (this.states.get(workspace) !== state) log("info", "secrets manager checked", { workspace, manager: resolver.scheme, state });
      this.states.set(workspace, state);
      if (state !== "unreachable") return;
      await this.timers.delay(this.backoff(attempt));
    }
  }

  // A check that outlasts its time limit answers unreachable; its late answer is dropped.
  private check(resolver: Resolver): Promise<ManagerState> {
    const timeout = this.timers.delay(CHECK_TIMEOUT_MS).then((): ManagerState => "unreachable");
    return Promise.race([resolver.check(), timeout]);
  }

  private backoff(attempt: number): number {
    const base = Math.min(RETRY_BASE_MS * 2 ** attempt, RETRY_MAX_MS);
    return base + this.timers.random() * (base / 2);
  }

  resolverFor(workspaceId: string): Resolver | undefined {
    return this.resolvers.get(workspaceId);
  }

  // Resolves references with the workspace's own token; a workspace with no token on this host fails every one. What
  // the manager answered also keeps the reported state true: it answered, so it is ready; nothing got through, so it
  // is unreachable. A rejected token stays rejected.
  async resolve(workspaceId: string, refs: string[]): Promise<Map<string, ResolveResult>> {
    const resolver = this.resolvers.get(workspaceId);
    if (!resolver) return new Map(refs.map((ref) => [ref, failed("no_token")]));
    const results = await resolver.resolveAll(refs);
    this.follow(workspaceId, [...results.values()]);
    return results;
  }

  private follow(workspaceId: string, results: ResolveResult[]): void {
    const current = this.states.get(workspaceId);
    if (current === undefined || current === "token rejected" || results.length === 0) return;
    this.states.set(workspaceId, results.every((r) => !r.ok && r.error === "unreachable") ? "unreachable" : "ready");
  }

  // Whether code of this workspace may run here at all, a dry run's included.
  serves(workspaceId: string): boolean {
    return this.tokens.size === 0 || (this.tokens.size === 1 && this.tokens.has(workspaceId));
  }

  // The targets this host may run. Every automation on it can read its tokens, so with a token held only that token's
  // workspace's automations run, and tokens of two workspaces run none; the server refuses such placements, this
  // catches one it let through.
  servable(targets: AutomationTarget[]): AutomationTarget[] {
    return targets.filter((target) => {
      if (this.serves(target.workspace_id)) return true;
      if (!this.refused.has(target.id)) {
        this.refused.add(target.id);
        log("error", "automation not run: this host holds a 1Password token for another workspace", {
          automationId: target.id,
          workspace: target.workspace,
        });
      }
      return false;
    });
  }

  // Tells the server the states once every token's first outcome is known, and again whenever they change; empty
  // included so a removed token clears. A failed report is tried again at the next poll.
  async report(api: AutomationsApi, serverUrl: string, credential: string): Promise<void> {
    if (this.states.size < this.tokens.size) return;
    const reports: ManagerReport[] = [...this.resolvers].map(([workspace, resolver]) => ({
      workspace_id: workspace,
      manager: resolver.scheme,
      state: this.states.get(workspace) ?? "unreachable",
    }));
    const snapshot = JSON.stringify(reports);
    if (snapshot === this.lastReported) return;
    try {
      await api.reportManagers(serverUrl, credential, reports);
      this.lastReported = snapshot;
    } catch (err) {
      log("warn", "failed to report secrets managers", { error: err instanceof Error ? err.message : String(err) });
    }
  }
}
