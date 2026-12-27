import { HistoryIcon, ChevronDownIcon } from "lucide-react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";

import type { PlayRunHealth } from "@nexul/client-core/plays";
import { PLAY_STAGE_LABELS, PLAY_STAGES, PLAY_TOOLSET_HINTS, type PlayToolset } from "@nexul/client-core/plays";
import { nameMax } from "@nexul/client-core/textLimits";

import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { TextBehindNotice } from "@/components/TextBehindNotice";
import { Checkbox } from "@/components/ui/checkbox";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ActionButton } from "@/components/action/ActionButton";
import { ComposerSection, InlineSelect } from "@/components/autoplay/ComposerControls";
import { EditorFooter, UnfoldedEditor } from "@/components/agent/UnfoldedEditor";
import { PlayCasesSection } from "@/components/agent/PlayCasesSection";
import { PlayRunStatsSection } from "@/components/agent/PlayRunStatsSection";
import { PlayMcpServers } from "@/components/mcp/PlayMcpServers";
import { PlayInputsField } from "@/components/play/PlayInputsField";
import { PlayMemoriesSwitch } from "@/components/play/PlayMemoriesSwitch";
import { PlayModelField } from "@/components/play/PlayModelField";
import { PlayNeedsField } from "@/components/play/PlayNeedsField";
import { menuItemClass } from "@/components/MenuItem";
import { playLabelError, useUpdatePlay } from "@/hooks/PlayHooks";
import { useActionState } from "@/hooks/useActionState";
import { useConfirmPlayRename } from "@/hooks/useConfirmPlayRename";
import { useEntityActions } from "@/hooks/useEntityActions";
import { useRowLeaveGuard } from "@/hooks/useLeaveGuard";
import { usePlayMenu } from "@/hooks/usePlayMenu";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { changesBetween } from "@/lib/changes";
import { PLAY_REPOSITORIES, PLAY_REPOSITORY_LABELS, PLAY_TOOLSET_OPTIONS, playToFormData, SavePlayFormSchema, type Play, type SavePlayFormData } from "@/models/Play";

interface PlayProjectsPickerProps {
  excluded: string[];
  onChange: (excluded: string[]) => void;
  disabled: boolean;
}

const summary = (shown: number, total: number) => {
  if (total === 0) return "No projects yet";
  if (shown === total) return `All ${total} projects`;
  if (shown === 0) return "No projects";
  return `${shown} of ${total} projects`;
};

// The projects the play's button shows in; the play stores the ones left out.
const PlayProjectsPicker = ({ excluded, onChange, disabled }: PlayProjectsPickerProps) => {
  const { data: projects } = useFetchProjects();
  const all = projects ?? [];
  const shown = all.filter((project) => !excluded.includes(project.id));
  const toggle = (id: string) => onChange(excluded.includes(id) ? excluded.filter((value) => value !== id) : [...excluded, id]);

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="Projects"
          disabled={disabled}
          className="hit-area flex h-8 w-full max-w-xs items-center justify-between gap-1.5 rounded-md border border-input px-2.5 text-left text-sm shadow-xs transition-[border-color] duration-150 ease-standard hover:border-foreground/25 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-input/20"
        >
          <span className="truncate">{summary(shown.length, all.length)}</span>
          <ChevronDownIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="max-h-72 w-64 overflow-y-auto p-1">
        {all.map((project) => (
          <label key={project.id} className={`${menuItemClass} cursor-pointer`}>
            <Checkbox checked={!excluded.includes(project.id)} onCheckedChange={() => toggle(project.id)} />
            <span className="truncate">{project.name}</span>
          </label>
        ))}
      </PopoverContent>
    </Popover>
  );
};

const STAGE_OPTIONS = PLAY_STAGES.map((stage) => ({ value: stage, label: PLAY_STAGE_LABELS[stage] }));
const DISCARD_MESSAGE = "Your changes to this play will be lost.";
const REPOSITORY_OPTIONS = PLAY_REPOSITORIES.map((repository) => ({ value: repository, label: PLAY_REPOSITORY_LABELS[repository] }));

interface PlayEditorProps {
  play: Play & Partial<PlayRunHealth>;
  onClose: () => void;
  onHistory: () => void;
}

// A play's own settings unfolded under its row: the same fields and rules as its create form, laid out as label rows.
export const PlayEditor = ({ play, onClose, onHistory }: PlayEditorProps) => {
  const answer = useEntityActions("play", play.id);
  const write = useActionState({ permission: "plays:write", answer: answer("plays:write"), verb: "edit plays" });
  const form = useForm<SavePlayFormData>({ resolver: zodResolver(SavePlayFormSchema), defaultValues: playToFormData(play), disabled: write.state !== "live" });
  const { control, register, setValue, setError, watch, formState } = form;
  const update = useUpdatePlay(play.workspace_id);
  const confirmRename = useConfirmPlayRename(play.workspace_id);
  const { onDelete } = usePlayMenu(play);
  const stage = watch("show_when_stage");
  const repository = watch("repository");
  const toolset = watch("toolset");
  const excluded = watch("excluded_project_ids");
  const opened = formState.defaultValues?.instructions;
  const instructionsBehind = !!formState.dirtyFields.instructions && play.instructions !== opened && play.instructions !== watch("instructions");

  const close = useRowLeaveGuard(formState.isDirty, play.id, DISCARD_MESSAGE, onClose);

  const save = form.handleSubmit(async (data) => {
    // The route replaces the whole play, so what this person left alone goes as it is now, not as it was on opening.
    const input = { ...playToFormData(play), ...changesBetween(formState.defaultValues as SavePlayFormData, data) };
    if (!(await confirmRename(play, input.label))) {
      setValue("label", play.label);
      return;
    }
    try {
      await update.mutateAsync({ playId: play.id, input });
      close();
    } catch (error) {
      const taken = playLabelError(error);
      if (taken) setError("label", { type: "server", message: taken }, { shouldFocus: true });
    }
  });

  return (
    <UnfoldedEditor label={`Edit ${play.label}`}>
      <PlayRunStatsSection play={play} />
      <ComposerSection title="Name">
        <Input aria-label="Name" maxLength={nameMax} aria-invalid={!!formState.errors.label || undefined} className="max-w-md" {...register("label")} />
        {formState.errors.label && <p className="text-xs text-destructive">{formState.errors.label.message}</p>}
      </ComposerSection>
      {play.type === "ticket" && (
        <ComposerSection title="Button shows in">
          <InlineSelect label="Button shows in" value={stage} options={STAGE_OPTIONS} onChange={(value) => setValue("show_when_stage", value, { shouldDirty: true })} disabled={formState.disabled} />
          <p className="text-xs text-muted-foreground">The stage where its button appears on a ticket</p>
        </ComposerSection>
      )}
      <ComposerSection title="Description">
        <Textarea aria-label="Description" rows={2} placeholder="One line shown as a tooltip" {...register("description")} />
      </ComposerSection>
      <ComposerSection title="Instructions">
        <Textarea aria-label="Instructions" rows={8} placeholder="What the Agent should do on this run" className="technical max-h-52 overflow-y-auto" {...register("instructions")} />
        {instructionsBehind && <TextBehindNotice onLoadTheirs={() => form.resetField("instructions", { defaultValue: play.instructions })} />}
      </ComposerSection>
      {play.type === "ticket" && <PlayCasesSection play={play} />}
      <ComposerSection title="Inputs">
        <PlayInputsField control={control} register={register} disabled={!!formState.disabled} />
      </ComposerSection>
      <ComposerSection title="Works in">
        <InlineSelect label="Works in" value={repository} options={REPOSITORY_OPTIONS} onChange={(value) => setValue("repository", value as Play["repository"], { shouldDirty: true })} disabled={formState.disabled} />
      </ComposerSection>
      <ComposerSection title="Model">
        <PlayModelField control={control} />
      </ComposerSection>
      <ComposerSection title="Nexul tools">
        <InlineSelect label="Nexul tools" value={toolset} options={PLAY_TOOLSET_OPTIONS} onChange={(value) => setValue("toolset", value as PlayToolset, { shouldDirty: true })} disabled={formState.disabled} />
        <p className="text-xs text-muted-foreground">{PLAY_TOOLSET_HINTS[toolset]}</p>
        {toolset === "tickets_docs" && <PlayMemoriesSwitch control={control} />}
      </ComposerSection>
      <PlayMcpServers play={play} disabled={!!formState.disabled} />
      <ComposerSection title="Projects">
        <PlayProjectsPicker excluded={excluded} onChange={(next) => setValue("excluded_project_ids", next, { shouldDirty: true })} disabled={!!formState.disabled} />
        <p className="text-xs text-muted-foreground">Leave a project out and its button disappears there</p>
      </ComposerSection>
      <ComposerSection title="Needs">
        <PlayNeedsField control={control} bare />
      </ComposerSection>
      <EditorFooter dirty={formState.isDirty} discard={DISCARD_MESSAGE} onClose={close} saving={update.isPending} onSave={write.state === "live" ? () => void save() : undefined}>
        {onDelete && (
          <ActionButton permission="plays:delete" verb="delete plays" type="button" variant="ghost" liveClassName="text-destructive hover:text-destructive" onClick={onDelete}>
            Delete
          </ActionButton>
        )}
        <ActionButton permission="plays:read" verb="read play history" icon={HistoryIcon} type="button" variant="outline" onClick={onHistory}>
          History
        </ActionButton>
      </EditorFooter>
    </UnfoldedEditor>
  );
};
