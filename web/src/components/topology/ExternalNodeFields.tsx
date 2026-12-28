import type { Control } from "react-hook-form";

import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { ExternalLabel, type ExternalNodeFormData } from "@/models/Topology";

const LABELS: Record<ExternalLabel, string> = { domain: "Domain", tunnel: "Tunnel", proxy: "Proxy", database: "Database", api: "API", other: "Other" };

// What a hand-drawn node outside Nexul says about itself, in the add and the edit dialog.
export const ExternalNodeFields = ({ control }: { control: Control<ExternalNodeFormData> }) => (
  <>
    <FormInput control={control} name="name" label="Name" placeholder="Cloudflare" />
    <FormSelect control={control} name="label" label="Label" options={Object.values(ExternalLabel).map((value) => ({ value, label: LABELS[value] }))} />
    <FormInput control={control} name="url" label="URL (optional)" placeholder="https://example.com" />
  </>
);
