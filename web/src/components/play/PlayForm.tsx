import { Controller } from "react-hook-form";

import { PLAY_STAGE_LABELS, PLAY_STAGES, PLAY_TOOLSET_HINTS } from "@nexul/client-core/plays";

import { PermissionCheckRow } from "@/components/access/PermissionCheckRow";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { PlayInputsField } from "@/components/play/PlayInputsField";
import { PlayMemoriesSwitch } from "@/components/play/PlayMemoriesSwitch";
import { PlayModelField } from "@/components/play/PlayModelField";
import { PlayNeedsField } from "@/components/play/PlayNeedsField";
import { FormSelect } from "@/components/ticket/FormSelect";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { playLabelError, useCreatePlay } from "@/hooks/PlayHooks";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { PLAY_REPOSITORIES, PLAY_REPOSITORY_LABELS, PLAY_TOOLSET_OPTIONS, PLAY_TYPE_LABELS, PLAY_TYPES, type SavePlayFormData } from "@/models/Play";

const TYPE_OPTIONS = PLAY_TYPES.map((type) => ({ value: type, label: PLAY_TYPE_LABELS[type] }));

const STAGE_OPTIONS = PLAY_STAGES.map((stage) => ({ value: stage, label: PLAY_STAGE_LABELS[stage] }));

const REPOSITORY_OPTIONS = PLAY_REPOSITORIES.map((repository) => ({ value: repository, label: PLAY_REPOSITORY_LABELS[repository] }));

// New play and Clone: a play's settings before it exists; an existing play is edited in its unfolded row.
export const PlayForm = ({ workspaceId }: { workspaceId: string }) => {
  const { control, register, watch, setValue, setError, onSubmit } = useFormDialogContext<SavePlayFormData>();
  const { data: projects } = useFetchProjects();
  const createPlay = useCreatePlay(workspaceId);
  const type = watch("type");
  const excludedProjectIds = watch("excluded_project_ids");
  const toolset = watch("toolset");

  onSubmit(async (input) => {
    const play = await createPlay.mutateAsync(input).catch((error: unknown) => {
      const taken = playLabelError(error);
      if (taken) setError("label", { type: "server", message: taken }, { shouldFocus: true });
      throw error;
    });
    return { id: play.id, ...input };
  });

  const toggleProject = (projectId: string) => {
    const next = excludedProjectIds.includes(projectId)
      ? excludedProjectIds.filter((id) => id !== projectId)
      : [...excludedProjectIds, projectId];
    setValue("excluded_project_ids", next, { shouldDirty: true });
  };

  return (
    <div className="space-y-4">
      <FormInput control={control} name="label" label="Label" placeholder="e.g. Fix with AI" autoFocus />

      <FormSelect
        control={control}
        name="type"
        label="Type"
        options={TYPE_OPTIONS}
        // Only a ticket play carries a stage, and it always needs one; switching type keeps that in sync.
        onChangeValue={(value) => setValue("show_when_stage", value === "ticket" ? "progress" : "")}
      />

      {type === "ticket" && (
        <FormSelect
          control={control}
          name="show_when_stage"
          label="Show when"
          options={STAGE_OPTIONS}
          placeholder="No stage"
        />
      )}

      <FormSelect control={control} name="repository" label="Works in" options={REPOSITORY_OPTIONS} />

      <div className="space-y-1">
        <FormSelect control={control} name="toolset" label="Nexul tools" options={PLAY_TOOLSET_OPTIONS} />
        <p className="text-xs text-muted-foreground">{PLAY_TOOLSET_HINTS[toolset]}</p>
      </div>

      {toolset === "tickets_docs" && <PlayMemoriesSwitch control={control} />}

      <div className="space-y-2">
        <span className="text-sm font-medium">Model</span>
        <PlayModelField control={control} />
      </div>

      <PlayNeedsField control={control} />

      <div className="space-y-2">
        <span className="text-sm font-medium">Inputs</span>
        <PlayInputsField control={control} register={register} />
      </div>

      <div className="space-y-2">
        <label htmlFor="description" className="text-sm font-medium">
          Description
        </label>
        <Controller
          control={control}
          name="description"
          render={({ field }) => (
            <Textarea id="description" placeholder="One line shown as a tooltip" {...field} />
          )}
        />
      </div>

      <div className="space-y-2">
        <label htmlFor="instructions" className="text-sm font-medium">
          Instructions
        </label>
        <Controller
          control={control}
          name="instructions"
          render={({ field }) => (
            <Textarea id="instructions" placeholder="What the Agent should do on this run" rows={6} {...field} />
          )}
        />
      </div>

      <div className="flex items-center justify-between rounded-md border border-border p-3">
        <label htmlFor="enabled" className="text-sm font-medium">
          Enabled
        </label>
        <Controller
          control={control}
          name="enabled"
          render={({ field }) => (
            <Switch id="enabled" checked={field.value} onCheckedChange={field.onChange} />
          )}
        />
      </div>

      <div className="space-y-2">
        <span className="text-sm font-medium">Excluded projects</span>
        <div className="max-h-40 space-y-1 overflow-y-auto rounded-lg border p-2">
          {projects?.map((project) => (
            <PermissionCheckRow
              key={project.id}
              checked={excludedProjectIds.includes(project.id)}
              onCheckedChange={() => toggleProject(project.id)}
            >
              <span>{project.name}</span>
            </PermissionCheckRow>
          ))}
          {projects && projects.length === 0 && (
            <p className="px-2 py-1 text-sm text-muted-foreground">No projects yet</p>
          )}
        </div>
      </div>
    </div>
  );
};
