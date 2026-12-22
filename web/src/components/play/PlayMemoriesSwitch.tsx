import { Controller, type Control } from "react-hook-form";

import { Switch } from "@/components/ui/switch";
import type { SavePlayFormData } from "@/models/Play";

// Lets a Tickets and docs play's runs write memories; off, they only propose them for a person to accept (ADR 0340).
export const PlayMemoriesSwitch = ({ control }: { control: Control<SavePlayFormData> }) => (
  <Controller
    control={control}
    name="writes_memories"
    render={({ field }) => (
      <label className="flex min-h-8 items-center justify-between gap-4 text-sm">
        <span>
          Writes memories
          <span className="block text-xs text-muted-foreground">Off, its runs only propose them for a person to accept</span>
        </span>
        <Switch checked={field.value} disabled={field.disabled} onCheckedChange={field.onChange} />
      </label>
    )}
  />
);
