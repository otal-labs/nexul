import { z } from "zod";

import { ContainerStatus, DeployStatus, DeployStrategy, type Runbook } from "@nexul/client-core/deployStates";
import type { DegradedEpisode, ErrorRateEpisode, ServiceOutage } from "@nexul/client-core/episode";

import { OverridesTextSchema } from "@/models/EnvFile";

// A stack owns one or more observed Container records. This is the canonical model for /api/stacks;
// models/Service.tsx keeps the older ServiceDef shape alive for the project-page "add service" flow until that
// flow moves onto the wizard.

export const DeployKind = {
  Build: "build",
  Deploy: "deploy",
} as const;

export type DeployKind = (typeof DeployKind)[keyof typeof DeployKind];

// A service is down while its outage is open, or when the runner last saw its container exited or stopped. Health counts
// these and the Services card lists them first, so the two always agree.
export const isServiceDown = (c: Pick<Container, "name" | "status">, outages: Pick<ServiceOutage, "service">[] | undefined): boolean =>
  c.status === ContainerStatus.Exited || c.status === ContainerStatus.Stopped || !!outages?.some((o) => o.service === c.name);

export interface BuildSource {
  repo_owner?: string;
  repo_name?: string;
  branch?: string;
  dockerfile?: string;
  compose_path?: string;
  // Builds a repository with neither file; a Dockerfile in a later commit goes first.
  railpack?: RailpackBuild;
}

// How a stack is built without a Dockerfile (internal/deploy/railpack.go); what is absent, Railpack finds on each build.
export interface RailpackBuild {
  language?: string;
  build_command?: string;
  start_command?: string;
  port: number;
  // The names of the stack's variables the build may read.
  variables?: string[];
}

export const DEFAULT_RAILPACK_PORT = 3000;

// Railpack's own names, as the server takes them.
export const RAILPACK_LANGUAGES = [
  { value: "cpp", label: "C++" },
  { value: "deno", label: "Deno" },
  { value: "dotnet", label: ".NET" },
  { value: "elixir", label: "Elixir" },
  { value: "gleam", label: "Gleam" },
  { value: "golang", label: "Go" },
  { value: "java", label: "Java" },
  { value: "node", label: "Node or Bun" },
  { value: "php", label: "PHP" },
  { value: "python", label: "Python" },
  { value: "ruby", label: "Ruby" },
  { value: "rust", label: "Rust" },
  { value: "shell", label: "Shell script" },
  { value: "staticfile", label: "Static files" },
  { value: "zig", label: "Zig" },
] as const;

export const railpackLanguage = (value: string): string => RAILPACK_LANGUAGES.find((l) => l.value === value)?.label ?? value;

// pattern is an exact branch name or a trailing wildcard; a wildcard rule always derives a clone.
export interface BranchDeployRule {
  pattern: string;
  docker_network: string;
  hostname_template?: string;
  name_suffix?: string;
  // Port the hostname template exposes; required whenever hostname_template is set (spec §3).
  port?: number;
  // A copy gets a hostname for each service the stack exposes, not only the one on port.
  expose_all?: boolean;
  // Env values that replace the base stack's in this rule's branch deployments only.
  overrides?: Record<string, string>;
  // Idle minutes until a copy's containers are stopped, to start again on its next request; absent or 0 is never.
  sleep_after_minutes?: number;
  // A copy opens only for a signed-in person who may read the stack.
  require_login?: boolean;
}

// An in-place rule redeploys the base stack itself, so it has no deployment of its own to override.
export const derivesClone = (rule: Pick<BranchDeployRule, "pattern" | "name_suffix">): boolean =>
  rule.pattern.trim().endsWith("*") || !!rule.name_suffix?.trim();

// Mirrors deploy.Stack.DefaultNetwork: the network the stack's own containers join.
export const defaultNetwork = (stack: Pick<Stack, "strategy" | "slug" | "docker_network">): string =>
  stack.strategy === "run" ? (stack.docker_network ?? "") : `${stack.slug}_default`;

// The stack's error-rate rule (internal/deploy/error_rate.go): 5xx above `percent` over the last `minutes` minutes, with
// at least `min_requests` requests. Off until switched on.
export interface ErrorRateRule {
  enabled: boolean;
  percent: number;
  minutes: number;
  min_requests: number;
}

export const DEFAULT_ERROR_RATE: ErrorRateRule = { enabled: false, percent: 5, minutes: 5, min_requests: 20 };

// Stack is a deploy stack definition (spec §2): a workload on one machine, with a strategy, owned by one project,
// or by the instance itself (a gateway), when project_id is empty.
export interface Stack {
  id: string;
  project_id: string;
  name: string;
  // Derived once from name at creation; the compose project name and default network prefix.
  slug: string;
  // The machine (not a specific runner) this stack targets; dispatch picks any idle runner on it.
  machine: string;
  // The machine that builds its images, when that is not the one it runs on.
  build_machine?: string;
  strategy: DeployStrategy;
  compose_path?: string;
  env?: Record<string, string>;
  // The server emptied every env and override value for this reader; only the keys are real.
  env_masked?: boolean;
  // The bundled service template it was made from; gone once a repository is attached.
  template?: string;
  docker_network?: string;
  ports?: string[];
  mounts?: string[];
  command?: string[];
  build_source?: BuildSource;
  branch_deploy_rules?: BranchDeployRule[];
  // Set on a branch deployment (a clone of a base stack); never present on the base stack itself.
  derived_from?: string;
  branch?: string;
  // A branch deployment's hostnames ask for a Nexul sign-in first; only its rule changes this.
  require_login?: boolean;
  // A stack adopted from machine discovery starts unmanaged until a repository is attached.
  managed: boolean;
  // Open a ticket in the project when a service crashes; only a stack with a project may switch it on.
  crash_tickets?: boolean;
  // The channel each crash, error-rate episode and recovery is posted to, and the bot of it that posts; empty posts as the system.
  crash_notice_conversation_id?: string;
  crash_notice_bot_id?: string;
  error_rate?: ErrorRateRule;
  // Variables whose secret value changed since the last deploy; absent when none did.
  secrets_changed?: string[];
  created_at: string;
  updated_at: string;
}

// A copy of a stack for one branch, with the hostnames that reach it, the rule's own first.
export interface BranchDeployment extends Stack {
  hostnames?: string[];
  sleep?: StackSleep;
}

// A copy's sleep (internal/deploy/sleep.go); absent for a stack that is no copy, or whose rule never lets it sleep.
export interface StackSleep {
  after_minutes: number;
  asleep: boolean;
  waking?: boolean;
  since?: string;
  // Why it could not be woken, and why it stays awake although its rule lets it sleep.
  error?: string;
  unavailable?: string;
}

// GET /api/stacks/orphaned: branch copies whose stack is gone, a page of them and how many there are.
export interface OrphanedCopies {
  items: BranchDeployment[];
  total: number;
}

// GET /api/stacks/{id} attaches the base stack's live branch deployments (empty for a derived stack) and the services that are down now.
export interface StackWithBranches extends Stack {
  branch_deployments?: BranchDeployment[];
  // The stack has deployed, so it stays a compose stack or a single container (internal/deploy keepStrategy).
  strategy_fixed?: boolean;
  sleep?: StackSleep;
  outages?: ServiceOutage[];
  // Containers that run while their healthcheck fails.
  degraded?: DegradedEpisode[];
  // Whether a runner on the stack's machine is connected, so a service that stops shows in outages at once.
  reporting?: boolean;
  // Set while the stack's 5xx share is over its rule; the time the last episode ended when that was within the hour.
  error_rate_episode?: ErrorRateEpisode | null;
  error_rate_recovered_at?: string | null;
  // Whether the viewer gets the stack's notices; everyone who reads a stack does until they turn it off.
  watching?: boolean;
  // The stack's runbook docs the viewer may open; one they can't is left out, not marked.
  runbooks?: Runbook[];
}

// A stack's last hour of requests, one slot a minute from `from`; null is a minute nobody could count, which is not zero
// (internal/deploy/request_counts.go). Counted is false for a stack with no hostname.
export interface StackRequests {
  counted: boolean;
  from: string;
  requests: (number | null)[];
  errors_5xx: (number | null)[];
  // Why the error-rate rule cannot watch this stack (no hostname, a Cloudflare token without analytics); empty when it can.
  error_rate_unavailable?: string;
}

export interface Deploy {
  id: string;
  kind?: DeployKind;
  stack_id: string;
  // service_id is a deprecated alias for stack_id, kept on the wire for one release.
  service_id?: string;
  service: string;
  target: string;
  image: string;
  status: DeployStatus;
  strategy: DeployStrategy;
  // The container's address on its docker network, reported by the runner at start.
  address?: string;
  triggered_by?: string;
  rule_id?: string;
  rule_name?: string;
  ticket_id?: string;
  pr_number?: number;
  ref?: string;
  commit?: string;
  // Only on a stack set to build without a Dockerfile: "railpack <version>", or "dockerfile" when the commit had one.
  built_with?: string;
  created_at: string;
  updated_at: string;
}

// The commit a deploy built: the one the runner reported, else the ref when it was already a full commit id.
export const deployCommit = (deploy: Pick<Deploy, "commit" | "ref">): string =>
  deploy.commit || (deploy.ref && /^[0-9a-f]{40}$/.test(deploy.ref) ? deploy.ref : "");

export const isRetryable = (deploy: Pick<Deploy, "status" | "commit" | "ref" | "image">, stack: Pick<Stack, "template">): boolean =>
  deploy.status === DeployStatus.Failed && !!(deploy.commit || deploy.ref || deploy.image || stack.template);

// What "Deploy now" asks for: a build of the branch when a repository is attached, nothing more for a template's stack,
// else the running image of a run stack.
export const deployNowInput = (
  stack: Pick<Stack, "build_source" | "strategy" | "template">,
  image: string | undefined,
): { ref?: string; image?: string } | undefined => {
  if (stack.template) return {};
  if (stack.build_source) return stack.build_source.branch ? { ref: stack.build_source.branch } : undefined;
  return stack.strategy === DeployStrategy.Run && image ? { image } : undefined;
};

export const deployPath = (deploy: Pick<Deploy, "id" | "stack_id">): string =>
  `/stacks/${deploy.stack_id}/deploys/${deploy.id}`;

// Declared is the compose/run parse's view of a container, before anything has been observed running.
export interface Declared {
  image?: string;
  build?: string;
  ports?: string[];
  env_keys?: string[];
}

// One docker network a container joined, with its address on it (reported by the runner).
export interface ContainerNetwork {
  name: string;
  address?: string;
}

// Container is one observed container belonging to a stack: a compose service, or a run stack's single
// container. Created pending at stack creation from the parse (declared); updated from every observation report.
export interface Container {
  id: string;
  stack_id: string;
  // The compose service name; a run stack's single service is named after the stack's slug.
  name: string;
  declared: Declared;
  container_name?: string;
  image?: string;
  status: ContainerStatus;
  networks?: ContainerNetwork[];
  // "host:container/proto" when published on the host, "container/proto" when reachable only on its networks.
  ports?: string[];
  observed_at?: string;
  // Whether the container has a healthcheck, which a deploy needs to swap it; absent until a runner reports it.
  healthcheck?: boolean;
}

export interface ContainerPort {
  container: number;
  host?: string;
  proto: string;
}

// Also reads a run stack's declared "host:container" form, which carries no protocol.
export const parseContainerPort = (entry: string): ContainerPort | undefined => {
  const [binding = "", proto = "tcp"] = entry.split("/");
  const parts = binding.split(":");
  const container = Number(parts.pop());
  if (!Number.isInteger(container) || container <= 0) return undefined;
  if (parts.length === 0) return { container, proto };
  return { container, host: parts.join(":"), proto };
};

export const RuleFormSchema = z.object({
  pattern: z.string().trim().min(1, "Branch pattern is required"),
  docker_network: z.string().trim().min(1, "Docker network is required"),
  hostname_template: z.string().trim(),
  name_suffix: z.string().trim(),
  port: z.string().trim(),
  // KEY=value lines, the same text block the env editors use.
  overrides: OverridesTextSchema,
});

export type RuleFormData = z.infer<typeof RuleFormSchema>;

export const RuleOverridesFormSchema = z.object({ overrides: z.string() });

export type RuleOverridesFormData = z.infer<typeof RuleOverridesFormSchema>;

export const ErrorRateFormSchema = z.object({
  percent: z.coerce.number<number>().min(0.1, "Enter a limit of at least 0.1%").max(100, "A limit can't pass 100%"),
  minutes: z.coerce.number<number>().int("Enter whole minutes").min(1, "Enter at least 1 minute").max(60, "Enter at most 60 minutes"),
  min_requests: z.coerce.number<number>().int("Enter a whole number of requests").min(1, "Enter at least 1 request").max(1_000_000, "Enter at most 1,000,000 requests"),
});
export type ErrorRateFormData = z.infer<typeof ErrorRateFormSchema>;

export const DeployRefFormSchema = z.object({
  ref: z.string().trim().min(1, "Ref is required"),
});
export type DeployRefFormData = z.infer<typeof DeployRefFormSchema>;

// Wizard-facing shapes.
export const StackStrategies = ["compose", "run"] as const;
export type StackStrategy = (typeof StackStrategies)[number];

export type CreateStackInput = Partial<Stack> & {
  name: string;
  project_id: string;
  machine: string;
  strategy: StackStrategy;
  declared?: Record<string, Declared>;
  // Attaches build_source's repo to the project first, a no-op if it's already linked.
  link_repository?: boolean;
  // Enqueues the first deploy; ref defaults server-side to build_source.branch when omitted.
  deploy?: boolean;
  ref?: string;
};

// The one extra field POST /api/stacks' 201 body carries over a plain Stack when `deploy: true` was sent.

export interface StackDeployRef {
  id: string;
  stack_id: string;
  status: string;
  kind: string;
}

// deploy_error is why the first deploy of a stack made from a template did not start; the stack exists all the same.
export type CreateStackResponse = Stack & { deploy?: StackDeployRef; deploy_error?: string };
