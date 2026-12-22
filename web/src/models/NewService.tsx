import { z } from "zod";

import type { NewService, NewServiceAnswers, NewServiceStepKind } from "@nexul/client-core/newService";

import { fullHostname } from "@/models/DNS";
import type { Candidate } from "@/models/Repository";

export const newServiceStepLabels: Record<NewServiceStepKind, string> = {
  repository: "Repository",
  attach: "Attached",
  stack: "Stack",
  deploy: "Deploy",
  hostname: "Hostname",
};

export const NewServiceFormSchema = z.object({
  owner: z.string().min(1, "Pick an account"),
  name: z.string().trim().min(1, "Name is required").max(100, "Up to 100 characters").regex(/^[\w.-]+$/, "Letters, numbers, dots, hyphens and underscores"),
  visibility: z.enum(["private", "public"]),
  machine: z.string().trim().min(1, "Machine is required"),
  path: z.string(),
  subdomain: z.string().trim(),
  zone: z.string(),
  service: z.string(),
  port: z.coerce.number<number>().int().min(0).max(65535, "Up to 65535"),
});
export type NewServiceFormData = z.infer<typeof NewServiceFormSchema>;

// A service and port of the candidate the hostname goes to: the first that names a port.
export const routeOf = (candidate: Candidate | undefined): { service: string; port: number } => ({
  service: candidate?.kind === "compose" ? (candidate.reachable?.service ?? candidate.services[0]?.name ?? "") : "",
  port: candidate?.reachable?.port ?? candidate?.services[0]?.ports[0] ?? 0,
});

// Only what applies is sent: the hostname and what is behind it need a zone.
export const answersFrom = (template: string, f: NewServiceFormData): NewServiceAnswers => ({
  template,
  owner: f.owner,
  name: f.name,
  ...(f.visibility === "public" && { public: true }),
  machine: f.machine,
  path: f.path,
  ...(f.zone && { hostname: fullHostname(f.subdomain, f.zone), port: f.port, ...(f.service && { service: f.service }) }),
});

// The step a run stopped at or is on, undefined once every one is done.
export const currentStep = (run: NewService) => run.steps.find((s) => s.status !== "done");
