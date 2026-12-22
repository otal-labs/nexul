import { ArrowDownIcon, ArrowUpIcon, XIcon } from "lucide-react";
import { Controller, type UseFormReturn } from "react-hook-form";

import type { PipelineStepKind } from "@nexul/client-core/pipelines";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { WorkspacePlay } from "@/models/Play";

export interface PipelineFields {
  name: string;
  steps: { kind: PipelineStepKind; name: string; play_id: string; role_id: string }[];
}

const ANYONE = "anyone";

interface PipelineStepFieldsProps {
  form: UseFormReturn<PipelineFields>;
  index: number;
  kind: PipelineStepKind;
  plays: WorkspacePlay[];
  roles: { id: string; name: string }[];
  last: boolean;
  onMove: (to: number) => void;
  onRemove: () => void;
}

// A play or role the pipeline names that the list lacks stays picked, so another step can be saved around it.
const withPicked = (options: { id: string; name: string }[], picked: string, gone: string) =>
  picked && !options.some((o) => o.id === picked) ? [...options, { id: picked, name: gone }] : options;

export const PipelineStepFields = ({ form, index, kind, plays, roles, last, onMove, onRemove }: PipelineStepFieldsProps) => {
  const errors = form.formState.errors.steps?.[index];
  const label = `Step ${index + 1}`;
  const ticketPlays = plays.filter((p) => p.type === "ticket").map((p) => ({ id: p.id, name: p.label }));
  return (
    <li className="flex min-w-0 items-center gap-2 rounded-md border border-border px-3 py-2">
      <span className="w-5 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{index + 1}</span>
      {kind === "play" && (
        <Controller
          control={form.control}
          name={`steps.${index}.play_id`}
          rules={{ required: true }}
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger ref={field.ref} aria-label={`${label}: play`} aria-invalid={!!errors?.play_id} className="min-w-0 flex-1 [&>span]:truncate" onBlur={field.onBlur}>
                <SelectValue placeholder="Pick a play" />
              </SelectTrigger>
              <SelectContent>
                {withPicked(ticketPlays, field.value, "A play that is gone, or you can't see").map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      )}
      {kind === "gate" && (
        <div className="grid min-w-0 flex-1 grid-cols-2 gap-2">
          <Input aria-label={`${label}: gate name`} placeholder="Gate name" maxLength={80} aria-invalid={!!errors?.name} {...form.register(`steps.${index}.name`, { required: true })} />
          <Controller
            control={form.control}
            name={`steps.${index}.role_id`}
            render={({ field }) => (
              <Select value={field.value || ANYONE} onValueChange={(v) => field.onChange(v === ANYONE ? "" : v)}>
                <SelectTrigger aria-label={`${label}: who decides`} className="w-full min-w-0 [&>span]:truncate" onBlur={field.onBlur}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ANYONE}>Any ticket editor</SelectItem>
                  {withPicked(roles, field.value, "A deleted role").map((r) => (
                    <SelectItem key={r.id} value={r.id}>
                      {r.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
      )}
      <div className="flex shrink-0">
        <Button type="button" variant="ghost" size="icon" className="size-8" aria-label={`Move ${label.toLowerCase()} up`} disabled={index === 0} onClick={() => onMove(index - 1)}>
          <ArrowUpIcon />
        </Button>
        <Button type="button" variant="ghost" size="icon" className="size-8" aria-label={`Move ${label.toLowerCase()} down`} disabled={last} onClick={() => onMove(index + 1)}>
          <ArrowDownIcon />
        </Button>
        <Button type="button" variant="ghost" size="icon" className="size-8" aria-label={`Remove ${label.toLowerCase()}`} onClick={onRemove}>
          <XIcon />
        </Button>
      </div>
    </li>
  );
};
