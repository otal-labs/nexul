import type { Control } from "react-hook-form";
import { z } from "zod";

import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { ExternalLabel } from "@/models/Topology";

const LABELS: Record<ExternalLabel, string> = { domain: "Domain", tunnel: "Tunnel", proxy: "Proxy", database: "Database", api: "API", other: "Other" };

export const externalNodeSchema = z.object({
  name: z.string().trim().min(1, "Name is required"),
  label: z.enum(ExternalLabel),
  url: z.string().trim(),
});

export type ExternalNodeFormData = z.infer<typeof externalNodeSchema>;

// What a hand-drawn node outside Nexul says about itself, in the add and the edit dialog.
export const ExternalNodeFields = ({ control }: { control: Control<ExternalNodeFormData> }) => (
  <>
    <FormInput control={control} name="name" label="Name" placeholder="Cloudflare" />
    <FormSelect control={control} name="label" label="Label" options={Object.values(ExternalLabel).map((value) => ({ value, label: LABELS[value] }))} />
    <FormInput control={control} name="url" label="URL (optional)" placeholder="https://example.com" />
  </>
);
