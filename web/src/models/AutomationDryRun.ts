import { FileTerminalIcon, GlobeIcon, NetworkIcon, PlugIcon, type LucideIcon } from "lucide-react";

import type { AutomationRunOutcome } from "@/enums/Automation";
import { formatRelativeTime } from "@/utils/TimeUtility";

export type DryRunCallKind = "api" | "web" | "connection" | "program";

// Mirrors internal/automations/dryrun.go's DryRunCall.
export interface AutomationDryRunCall {
  kind: DryRunCallKind;
  method: string;
  target: string;
  body?: string;
  status?: number;
  made_up: boolean;
  out_of_scope?: boolean;
}

export interface AutomationDryRunEvent {
  // Absent for a topic's sample.
  id?: string;
  topic: string;
  subject?: string;
  created_at?: string;
}

export interface AutomationDryRunEvents {
  topics: string[];
  events: AutomationDryRunEvent[];
}

export interface AutomationDryRun {
  outcome: Exclude<AutomationRunOutcome, "crash">;
  returned?: string;
  error?: string;
  duration_ms: number;
  logs: string;
  calls: AutomationDryRunCall[];
  truncated: boolean;
  warning: string;
}

export interface AutomationDryRunRequest {
  version_id?: string;
  event_id?: string;
  topic?: string;
}

export const dryRunCallIcons: Record<DryRunCallKind, LucideIcon> = {
  api: PlugIcon,
  web: GlobeIcon,
  connection: NetworkIcon,
  program: FileTerminalIcon,
};

// What became of a call: a real read says what it got, anything else that it was not made and what the code was told.
export const dryRunCallNote = (call: AutomationDryRunCall): string => {
  if (!call.made_up) return `Read, ${call.status}`;
  if (call.out_of_scope) return "Not made. A real run is refused here: the token's scopes don't allow it";
  if (call.status === undefined) return "Not made, and the code got an error";
  if (call.method === "GET" && call.kind === "api") return "Answered from what this dry run made up";
  return "Not made, and the code got a made-up answer";
};

// A body as sent, indented when it is JSON.
export const dryRunBody = (body: string): string => {
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
};

// "ticket.created · STO-1 Fix the cart · 2h ago"
export const dryRunEventLabel = (event: AutomationDryRunEvent): string =>
  [event.topic, event.subject, event.created_at && formatRelativeTime(event.created_at)].filter(Boolean).join(" · ");
