import { z } from "zod";

import type { SettingsStatusTone } from "@/components/settings/SettingsStatus";
import type { ServiceDef } from "@/models/Service";

export type StatusState = "operational" | "degraded" | "down";

export interface StatusPageStack {
  stack_id: string;
  name: string;
}

export interface StatusPage {
  project_id: string;
  public: boolean;
  url?: string;
  title: string;
  stacks: StatusPageStack[];
  updated_at: string;
}

export interface StatusIncident {
  id: string;
  stack_id: string;
  name: string;
  state: StatusState;
  started_at: string;
  ended_at?: string;
  summary: string;
  written: boolean;
}

export interface StatusPageView {
  page: StatusPage | null;
  incidents: StatusIncident[];
}

export const MAX_STATUS_STACKS = 20;
export const MAX_INCIDENT_SUMMARY = 200;

export const stateTone: Record<StatusState, SettingsStatusTone> = { operational: "success", degraded: "warning", down: "destructive" };

export const StatusPageFormSchema = z
  .object({
    public: z.boolean(),
    title: z.string().trim().min(1, "Give the page a title").max(80, "At most 80 characters"),
    rows: z.array(
      z.object({ stack_id: z.string(), stack: z.string(), listed: z.boolean(), name: z.string().trim().max(60, "At most 60 characters") }),
    ),
  })
  .superRefine((form, ctx) => {
    form.rows.forEach((row, i) => {
      if (row.listed && !row.name) ctx.addIssue({ code: "custom", path: ["rows", i, "name"], message: "Name it as strangers should read it" });
    });
    if (form.rows.filter((row) => row.listed).length > MAX_STATUS_STACKS) {
      ctx.addIssue({ code: "custom", path: ["public"], message: `List at most ${MAX_STATUS_STACKS} services` });
    }
    if (form.public && !form.rows.some((row) => row.listed)) {
      ctx.addIssue({ code: "custom", path: ["public"], message: "List a service before the page goes public" });
    }
  });

export type StatusPageFormData = z.infer<typeof StatusPageFormSchema>;

// Every base stack of the project is a row; a listed one keeps the name its Owner typed, an unlisted one starts blank so
// no internal name reaches strangers unless someone types it.
export const statusPageValues = (view: StatusPageView, services: ServiceDef[]): StatusPageFormData => {
  const listed = new Map((view.page?.stacks ?? []).map((s, i) => [s.stack_id, { name: s.name, at: i }]));
  const rows = services
    .filter((s) => !s.derived_from)
    .map((s) => ({ stack_id: s.id, stack: s.name, listed: listed.has(s.id), name: listed.get(s.id)?.name ?? "" }))
    .sort((a, b) => (listed.get(a.stack_id)?.at ?? MAX_STATUS_STACKS) - (listed.get(b.stack_id)?.at ?? MAX_STATUS_STACKS));
  return { public: view.page?.public ?? false, title: view.page?.title ?? "", rows };
};

export const statusPageInput = (data: StatusPageFormData) => ({
  public: data.public,
  title: data.title,
  stacks: data.rows.filter((row) => row.listed).map((row) => ({ stack_id: row.stack_id, name: row.name })),
});
