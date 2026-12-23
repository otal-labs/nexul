import { z } from "zod";

import { DEFAULT_RAILPACK_PORT, type RailpackBuild } from "@/models/Stack";

const names = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);

export const RailpackFormSchema = z.object({
  language: z.string(),
  build_command: z.string(),
  start_command: z.string(),
  port: z.string().refine((v) => /^\d+$/.test(v.trim()) && Number(v) >= 1 && Number(v) <= 65535, "A port is 1 to 65535"),
  variables: z.string().refine((v) => names(v).every((n) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(n)), "Names only, such as NPM_TOKEN"),
});

export type RailpackFormData = z.infer<typeof RailpackFormSchema>;

export const railpackDefaults = (build?: RailpackBuild): RailpackFormData => ({
  language: build?.language ?? "",
  build_command: build?.build_command ?? "",
  start_command: build?.start_command ?? "",
  port: String(build?.port ?? DEFAULT_RAILPACK_PORT),
  variables: build?.variables?.join(", ") ?? "",
});

// A field left empty stays out, so Railpack goes on finding it.
export const railpackFrom = (form: RailpackFormData): RailpackBuild => ({
  ...(form.language && { language: form.language }),
  ...(form.build_command.trim() && { build_command: form.build_command.trim() }),
  ...(form.start_command.trim() && { start_command: form.start_command.trim() }),
  port: Number(form.port),
  ...(names(form.variables).length > 0 && { variables: names(form.variables) }),
});
