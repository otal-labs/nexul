import { useState } from "react";
import { PlusIcon } from "lucide-react";
import { useFieldArray, useForm } from "react-hook-form";

import type { Pipeline, PipelineStep } from "@nexul/client-core/pipelines";

import { PipelineStepFields, type PipelineFields } from "@/components/pipeline/PipelineStepFields";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useCreatePipeline, useUpdatePipeline } from "@/hooks/PipelineHooks";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";
import { useFetchWorkspaceRoles } from "@/hooks/RoleHooks";
import { changesBetween } from "@/lib/changes";

const MAX_STEPS = 20;

interface PipelineDialogProps {
  workspaceId: string;
  // The one to change; without it the dialog makes a new one.
  pipeline?: Pipeline;
  onClose: () => void;
}

const newPlay = { kind: "play" as const, name: "", play_id: "", role_id: "" };
const newGate = { kind: "gate" as const, name: "", play_id: "", role_id: "" };

const stepFields = (s: PipelineStep) => ({ kind: s.kind, name: s.name ?? "", play_id: s.play_id ?? "", role_id: s.role_id ?? "" });
const fieldsOf = (pipeline: Pipeline | undefined): PipelineFields => ({ name: pipeline?.name ?? "", steps: pipeline?.steps.map(stepFields) ?? [newPlay, newGate, newPlay] });

export const PipelineDialog = ({ workspaceId, pipeline, onClose }: PipelineDialogProps) => {
  const create = useCreatePipeline(workspaceId);
  const update = useUpdatePipeline(workspaceId, pipeline?.id ?? "");
  const save = pipeline ? update : create;
  const { data: plays = [] } = useFetchWorkspacePlays(workspaceId);
  const { data: roles = [] } = useFetchWorkspaceRoles(workspaceId);
  const [opened] = useState(() => fieldsOf(pipeline));
  const form = useForm<PipelineFields>({ defaultValues: opened });
  const steps = useFieldArray({ control: form.control, name: "steps" });
  const full = steps.fields.length >= MAX_STEPS;

  const submit = form.handleSubmit((typed) => {
    const values = { ...fieldsOf(pipeline), ...changesBetween(opened, typed) };
    save.mutate(
      {
        workspace_id: workspaceId,
        name: values.name,
        steps: values.steps.map((s) => (s.kind === "play" ? { kind: s.kind, play_id: s.play_id } : { kind: s.kind, name: s.name, role_id: s.role_id })),
      },
      { onSuccess: onClose },
    );
  });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-xl">
        <form onSubmit={(e) => void submit(e)} className="grid min-w-0 gap-4">
          <DialogHeader>
            <DialogTitle>{pipeline ? "Edit pipeline" : "New pipeline"}</DialogTitle>
            <DialogDescription>Each play starts once the step before it is done. A gate waits for a person. Tickets it is already going on keep the steps they started with.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <label htmlFor="pipeline-name" className="text-sm font-medium">
              Name
            </label>
            <Input id="pipeline-name" maxLength={80} {...form.register("name", { required: true })} aria-invalid={!!form.formState.errors.name} />
          </div>
          <div className="grid gap-2">
            <p id="pipeline-steps" className="text-sm font-medium">
              Steps
            </p>
            <ol aria-labelledby="pipeline-steps" className="grid max-h-[50vh] gap-2 overflow-y-auto">
              {steps.fields.map((field, i) => (
                <PipelineStepFields
                  key={field.id}
                  form={form}
                  index={i}
                  kind={field.kind}
                  plays={plays}
                  roles={roles}
                  last={i === steps.fields.length - 1}
                  onMove={(to) => steps.move(i, to)}
                  onRemove={() => steps.remove(i)}
                />
              ))}
            </ol>
            <div className="flex gap-2">
              <Button type="button" variant="outline" size="sm" disabled={full} onClick={() => steps.append(newPlay)}>
                <PlusIcon />
                Play
              </Button>
              <Button type="button" variant="outline" size="sm" disabled={full} onClick={() => steps.append(newGate)}>
                <PlusIcon />
                Gate
              </Button>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending || steps.fields.length === 0}>
              {pipeline ? "Save" : "Create"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
};
