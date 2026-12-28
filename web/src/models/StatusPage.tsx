import { z } from "zod";

import type { StatusPageView, StatusState } from "@nexul/client-core/statusPage";

import type { SettingsStatusTone } from "@/components/settings/SettingsStatus";
import type { ServiceDef } from "@/models/Service";

export const MAX_STATUS_STACKS = 20;
export const MAX_INCIDENT_SUMMARY = 200;

export const stateTone: Record<StatusState, SettingsStatusTone> = { operational: "success", degraded: "warning", down: "destructive" };

export const StatusPageFormSchema = z
  .object({
    public: z.boolean(),
    title: z.string().trim().min(1, "Give the page a title").max(80, "At most 80 characters"),
    // By stack id, not position: someone else listing a service moves the others.
    rows: z.record(z.string(), z.object({ listed: z.boolean(), name: z.string().trim().max(60, "At most 60 characters") })),
  })
  .superRefine((form, ctx) => {
    const listed = Object.entries(form.rows).filter(([, row]) => row.listed);
    for (const [id, row] of listed) {
      if (!row.name) ctx.addIssue({ code: "custom", path: ["rows", id, "name"], message: "Name it as strangers should read it" });
    }
    if (listed.length > MAX_STATUS_STACKS) {
      ctx.addIssue({ code: "custom", path: ["public"], message: `List at most ${MAX_STATUS_STACKS} services` });
    }
    if (form.public && listed.length === 0) {
      ctx.addIssue({ code: "custom", path: ["public"], message: "List a service before the page goes public" });
    }
  });

export type StatusPageFormData = z.infer<typeof StatusPageFormSchema>;

// Every base stack of the project is a row, the listed ones first in the page's order.
export const statusPageServices = (view: StatusPageView, services: ServiceDef[]): ServiceDef[] => {
  const at = new Map((view.page?.stacks ?? []).map((s, i) => [s.stack_id, i]));
  return services.filter((s) => !s.derived_from).sort((a, b) => (at.get(a.id) ?? MAX_STATUS_STACKS) - (at.get(b.id) ?? MAX_STATUS_STACKS));
};

// A listed one keeps the name its Owner typed, an unlisted one starts blank so
// no internal name reaches strangers unless someone types it.
export const statusPageValues = (view: StatusPageView, services: ServiceDef[]): StatusPageFormData => {
  const names = new Map((view.page?.stacks ?? []).map((s) => [s.stack_id, s.name]));
  const rows = Object.fromEntries(statusPageServices(view, services).map((s) => [s.id, { listed: names.has(s.id), name: names.get(s.id) ?? "" }]));
  return { public: view.page?.public ?? false, title: view.page?.title ?? "", rows };
};

export const statusPageInput = (data: StatusPageFormData, services: ServiceDef[]) => ({
  public: data.public,
  title: data.title,
  stacks: services.flatMap(({ id }) => (data.rows[id]?.listed ? [{ stack_id: id, name: data.rows[id].name }] : [])),
});
