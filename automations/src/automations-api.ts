import type { DryRunReport, DryRunSpec } from "./dry-run.ts";
import type { ManagerState } from "./resolver.ts";
import { hostVersion } from "./version.ts";

// AutomationTarget is one automation placed on this host, with the host-scoped token its worker dials in with and its
// workspace: the id names the secrets manager token the host resolves its pool with, the slug is for logs.
export interface AutomationTarget {
  id: string;
  name: string;
  token: string;
  workspace_id: string;
  workspace: string;
}

// A secrets manager this host holds a token for in one workspace, by its id; manager is named by its reference scheme ("op").
export interface ManagerReport {
  workspace_id: string;
  manager: string;
  state: ManagerState;
}

export interface RemoteState {
  enabled: boolean;
  // The config values as JSON text, compared to tell when the worker's hello is out of date.
  configValues: string;
  activeVersionId: string | null;
  activeCode: string | null;
}

// A removed host is refused with {"error":"automations_host_removed"}; it uninstalls itself rather than retry.
export type AssignmentsResult = { removed: true } | { removed: false; automations: AutomationTarget[]; dryRuns?: DryRunSpec[] };

export interface AutomationsApi {
  fetchAssignments(serverUrl: string, credential: string): Promise<AssignmentsResult>;
  fetchState(target: AutomationTarget, serverUrl: string): Promise<RemoteState>;
  // Replaces what the server holds about this host's secrets managers.
  reportManagers(serverUrl: string, credential: string, managers: ManagerReport[]): Promise<void>;
}

// Polls never overlap, so a request the server never answers must end; long enough for a version's code on a slow line.
const deadline = (ms = 60_000): AbortSignal => AbortSignal.timeout(ms);

interface AutomationResponse {
  enabled: boolean;
  config_values: unknown;
}

interface VersionDiffResponse {
  active: { id: string; code: string } | null;
}

interface AssignmentsResponse {
  automations: AutomationTarget[];
  // Absent when none waits, and from a server older than dry runs.
  dry_runs?: DryRunSpec[];
}

export const httpAutomationsApi: AutomationsApi = {
  async fetchAssignments(serverUrl, credential) {
    const url = `${serverUrl}/api/automation-hosts/self/assignments`;
    // dry_runs says this host runs them; the server hands none to one that doesn't.
    const res = await fetch(`${url}?version=${encodeURIComponent(hostVersion)}&dry_runs=1`, {
      headers: { Authorization: `Bearer ${credential}` },
      signal: deadline(),
    });
    if (res.status === 401 && (await res.text()).includes('"automations_host_removed"')) return { removed: true };
    if (!res.ok) throw new Error(`GET ${url} failed: ${res.status}`);
    const body = (await res.json()) as AssignmentsResponse;
    return { removed: false, automations: body.automations, ...(body.dry_runs && { dryRuns: body.dry_runs }) };
  },

  reportManagers: (serverUrl, credential, managers) => postJSON(`${serverUrl}/api/automation-hosts/self/managers`, credential, { managers }),

  // The worker's own token reads its automation: a self-read needs no scope (CONTEXT.md, Self-read).
  async fetchState(target, serverUrl) {
    const headers = { Authorization: `Bearer ${target.token}` };
    const [automation, diff] = await Promise.all([
      fetchJSON<AutomationResponse>(`${serverUrl}/api/automations/${target.id}`, headers),
      fetchJSON<VersionDiffResponse>(`${serverUrl}/api/automations/${target.id}/versions/diff`, headers),
    ]);
    return {
      enabled: automation.enabled,
      configValues: JSON.stringify(automation.config_values ?? null),
      activeVersionId: diff.active?.id ?? null,
      activeCode: diff.active?.code ?? null,
    };
  },
};

// reportDryRun hands the server what a dry run did.
export const reportDryRun = (serverUrl: string, credential: string, id: string, report: DryRunReport): Promise<void> =>
  postJSON(`${serverUrl}/api/automation-hosts/self/dry-runs/${encodeURIComponent(id)}`, credential, report);

export async function postJSON(url: string, credential: string, body: unknown, timeoutMs?: number): Promise<void> {
  const res = await fetch(url, {
    method: "POST",
    headers: { Authorization: `Bearer ${credential}`, "Content-Type": "application/json" },
    body: JSON.stringify(body),
    signal: deadline(timeoutMs),
  });
  if (!res.ok) throw new Error(`POST ${url} failed: ${res.status}`);
}

async function fetchJSON<T>(url: string, headers: Record<string, string>): Promise<T> {
  const res = await fetch(url, { headers, signal: deadline() });
  if (!res.ok) throw new Error(`GET ${url} failed: ${res.status}`);
  return (await res.json()) as T;
}
