import { z } from "zod";

// One value a template's compose file reads from the stack's environment (internal/deploy/service_templates.go).
export interface TemplateVariable {
  name: string;
  label: string;
  hint?: string;
  default?: string;
  // Left empty, the server generates it.
  secret?: boolean;
  optional?: boolean;
}

// GET /api/stacks/templates: a compose file bundled with the server and the form that fills it in.
export interface ServiceTemplate {
  id: string;
  title: string;
  description: string;
  service: string;
  port: number;
  images: string[];
  volumes: string[];
  backup: string;
  first_steps: string;
  variables: TemplateVariable[];
}

export const templateFormSchema = (template: ServiceTemplate) =>
  z.object({
    name: z.string().trim().min(1, "Name is required"),
    machine: z.string().trim().min(1, "Machine is required"),
    env: z.object(
      Object.fromEntries(
        template.variables.map((v) => [v.name, v.secret || v.optional ? z.string().trim() : z.string().trim().min(1, `${v.label} is required`)]),
      ),
    ),
  });

export interface TemplateFormData {
  name: string;
  machine: string;
  env: Record<string, string>;
}

// What the form sends: only what was filled in, so the server makes the secrets left empty.
export const filledValues = (env: Record<string, string>): Record<string, string> =>
  Object.fromEntries(Object.entries(env).filter(([, value]) => value !== ""));
