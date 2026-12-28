import type { FieldValues, Path, PathValue, UseFormReturn } from "react-hook-form";

import { FormSelect } from "@/components/ticket/FormSelect";

interface ZoneSelectProps<T extends FieldValues> {
  form: UseFormReturn<T>;
  zones: { id: string; name: string }[];
}

// Fills both of the form's zone fields: the id the server takes, and the name the hostname is built from.
export const ZoneSelect = <T extends FieldValues & { zone_id: string; zone: string }>({ form, zones }: ZoneSelectProps<T>) => (
  <FormSelect
    control={form.control}
    name={"zone_id" as Path<T>}
    label="Zone"
    placeholder="Choose a zone…"
    options={zones.map((z) => ({ value: z.id, label: z.name }))}
    onChangeValue={(value) =>
      form.setValue("zone" as Path<T>, (zones.find((z) => z.id === value)?.name ?? "") as PathValue<T, Path<T>>, { shouldValidate: true })
    }
  />
);
