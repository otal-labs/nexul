import { FormProvider, useForm } from "react-hook-form";
import { useState } from "react";

import { subjectOf } from "@nexul/client-core/autoPlayText";

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { EditorFooter, UnfoldedEditor } from "@/components/agent/UnfoldedEditor";
import { ComputersSection } from "@/components/autoplay/ComputersSection";
import { ConditionsSection } from "@/components/autoplay/ConditionsSection";
import { DryRunResult } from "@/components/autoplay/DryRunResult";
import { LimitsSection } from "@/components/autoplay/LimitsSection";
import { MemoriesSection } from "@/components/autoplay/MemoriesSection";
import { MomentSection } from "@/components/autoplay/MomentSection";
import { PrioritySection } from "@/components/autoplay/PrioritySection";
import { RunOnSection } from "@/components/autoplay/RunOnSection";
import { ActionButton } from "@/components/action/ActionButton";
import { SweepDigestView } from "@/components/sweep/SweepDigestView";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useLatestCallback } from "@/hooks/useLatestCallback";
import { useRowLeaveGuard } from "@/hooks/useLeaveGuard";
import { useCreateAutoPlay, useDeleteAutoPlay, useDryRunAutoPlay, useUpdateAutoPlay } from "@/hooks/PlayHooks";
import { useFetchLastSweeps } from "@/hooks/SweepHooks";
import { changesBetween } from "@/lib/changes";
import { newAutoPlayRow } from "@/models/Agent";
import { newDraft, toDraft, toSaveRequest, type AutoPlay, type AutoPlayDraft } from "@/models/AutoPlay";
import type { Play } from "@/models/Play";
import { countsPhrase, inSentence, type Sweep } from "@/models/Schedule";
import { formatCalendarTime } from "@/utils/TimeUtility";

// "Last sweep today at 23:00: 4 finished, 1 asked", or "Sweeping since today at 23:00" while it goes.
const lineOf = (sweep: Sweep) => {
  if (!sweep.finished_at) return `Sweeping since ${inSentence(formatCalendarTime(sweep.fired_at))}`;
  const counts = countsPhrase(sweep.counts);
  return `Last sweep ${inSentence(formatCalendarTime(sweep.fired_at))}${counts ? `: ${counts}` : ": nothing matched"}`;
};

// A schedule auto play's latest sweep under its clauses, opening the sweep's digest; nothing until it has swept.
const LastSweepLine = ({ playId, autoPlayId }: { playId: string; autoPlayId: string }) => {
  const { data } = useFetchLastSweeps(playId);
  const [open, setOpen] = useState(false);
  const sweep = data?.[autoPlayId];
  if (!sweep) return null;
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-haspopup="dialog"
        className="inset-focus mb-2 ml-3.5 rounded-sm text-left text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
      >
        {lineOf(sweep)}
      </button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[calc(100dvh-4rem)] overflow-y-auto bg-popover sm:max-w-[min(40rem,calc(100%-2rem))]">
          <DialogTitle className="sr-only">Sweep</DialogTitle>
          <SweepDigestView sweepId={sweep.id} />
        </DialogContent>
      </Dialog>
    </>
  );
};

const DISCARD_MESSAGE = "Your changes to this auto play will be lost.";

interface AutoPlayEditorProps {
  play: Play;
  // null composes a new one.
  autoPlay: AutoPlay | null;
  onClose: () => void;
}

// An auto play's flat editor, unfolded under its row; Save and Cancel act on this auto play.
export const AutoPlayEditor = ({ play, autoPlay, onClose }: AutoPlayEditorProps) => {
  const subject = subjectOf(play.type);
  const can = useAreaAccess();
  const canWrite = can?.("editAutoPlays") ?? false;
  const form = useForm<AutoPlayDraft>({
    defaultValues: autoPlay ? toDraft(autoPlay, subject) : newDraft(subject),
    disabled: !canWrite,
  });
  const { isDirty } = form.formState;
  const { open: confirm } = useConfirmationDialog();
  const create = useCreateAutoPlay(play.workspace_id, play.id);
  const update = useUpdateAutoPlay(play.workspace_id, play.id);
  const remove = useDeleteAutoPlay(play.workspace_id, play.id);
  const dryRun = useDryRunAutoPlay(play.workspace_id, play.id);
  // The route replaces the whole auto play, so what this person left alone goes as it is now, not as it was on opening.
  const input = () => {
    const edited = form.getValues();
    if (!autoPlay) return toSaveRequest(edited);
    return toSaveRequest({ ...toDraft(autoPlay, subject), ...changesBetween(form.formState.defaultValues as AutoPlayDraft, edited) });
  };
  const test = () => dryRun.mutate({ id: autoPlay?.id ?? null, input: input() });

  const close = useRowLeaveGuard(isDirty, autoPlay?.id ?? newAutoPlayRow(play.id), DISCARD_MESSAGE, onClose);

  const save = useLatestCallback(async () => {
    try {
      if (autoPlay) await update.mutateAsync({ id: autoPlay.id, input: { ...input(), enabled: autoPlay.enabled } });
      if (!autoPlay) await create.mutateAsync(input());
      close();
    } catch {
      // The hook toasts why the server refused; the editor stays open with the edits.
    }
  });

  const destroy = useLatestCallback(async () => {
    if (!autoPlay) return;
    const ok = await confirm({
      title: "Delete this auto play?",
      message: "The play stops starting itself at this moment. Runs it already started keep their trails.",
      confirmLabel: "Delete auto play",
    });
    if (ok) remove.mutate(autoPlay.id, { onSuccess: close });
  });

  return (
    <UnfoldedEditor label={autoPlay ? "Edit auto play" : "New auto play"}>
      <FormProvider {...form}>
        <MomentSection />
        {autoPlay?.moment === "schedule" && (
          <div className="pb-3 @xl:pl-[8.5rem]">
            <LastSweepLine playId={autoPlay.play_id} autoPlayId={autoPlay.id} />
          </div>
        )}
        <ConditionsSection />
        <RunOnSection />
        <ComputersSection />
        <PrioritySection />
        <LimitsSection />
        <MemoriesSection />
        {dryRun.data && <DryRunResult run={dryRun.data} />}
        <EditorFooter
          dirty={isDirty}
          discard={DISCARD_MESSAGE}
          onClose={close}
          cancelLabel={canWrite ? "Cancel" : "Close"}
          saving={create.isPending || update.isPending}
          onSave={canWrite ? () => void save() : undefined}
        >
          {subject === "ticket" && (
            <ActionButton permission="autoplays:write" verb="test auto plays" type="button" variant="ghost" loading={dryRun.isPending} onClick={test}>
              Test
            </ActionButton>
          )}
          {autoPlay && (
            <ActionButton permission="autoplays:delete" verb="delete auto plays" type="button" variant="ghost" liveClassName="text-destructive hover:text-destructive" onClick={() => void destroy()}>
              Delete
            </ActionButton>
          )}
        </EditorFooter>
      </FormProvider>
    </UnfoldedEditor>
  );
};
