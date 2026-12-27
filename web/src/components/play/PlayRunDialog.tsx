import { CircleAlert } from "lucide-react";

import { unansweredInNewestRound } from "@nexul/client-core/clarification";

import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PlayRunForm } from "@/components/play/PlayRunForm";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useFetchMemoriesByProject } from "@/hooks/MemoryHooks";
import { useHarnessReadiness } from "@/hooks/PairingHooks";
import { useFetchLatestChoices } from "@/hooks/TrailHooks";
import { useFetchDocClarification } from "@/hooks/DocHooks";
import { canOpenRun, passOverLines } from "@/models/Pairing";
import type { Play, PlayType } from "@/models/Play";

interface UnansweredQuestionsSignalProps {
  docId: string;
}

// Says the doc's newest round still waits on answers before another round starts; a signal, never a block.
const UnansweredQuestionsSignal = ({ docId }: UnansweredQuestionsSignalProps) => {
  const { data } = useFetchDocClarification(docId);
  const unanswered = data && unansweredInNewestRound(data);
  if (!unanswered || unanswered.count === 0) return null;
  const noun = unanswered.count === 1 ? "question" : "questions";
  const verb = unanswered.count === 1 ? "is" : "are";
  return (
    <p className="flex items-center gap-1.5 text-sm text-muted-foreground">
      <CircleAlert className="size-4 shrink-0 text-warning" aria-hidden />
      {unanswered.count} {noun} in Round {unanswered.round} {verb} still unanswered
    </p>
  );
};

interface PlayRunDialogProps {
  play: Play;
  projectId: string;
  targetType: PlayType;
  targetId: string;
  // A stack run's deploy to diagnose.
  deployId?: string | undefined;
  open: boolean;
  onClose: () => void;
  // Seeds the run's own instructions and opens Where to run, for a run started again after it asked where.
  instructions?: string;
  askWhere?: boolean;
}

interface PlayRunDialogBodyProps {
  play: Play;
  projectId: string;
  targetType: PlayType;
  targetId: string;
  deployId?: string | undefined;
  instructions: string;
  askWhere: boolean;
  onDone: () => void;
}

// Loads what the form is seeded from; the form mounts once everything is here so its initial state needs no effect.
const PlayRunDialogBody = ({ play, projectId, targetType, targetId, deployId, instructions, askWhere, onDone }: PlayRunDialogBodyProps) => {
  // A role that runs plays may not read memories; the form then leaves the memory pickers out rather than fail.
  const canReadMemories = useAreaAccess(projectId)?.("memories");
  const memories = useFetchMemoriesByProject(canReadMemories ? projectId : "");
  const choices = useFetchLatestChoices(play.id, projectId);
  // Shares the resolve query's cache with the play button that gated this dialog open.
  const readiness = useHarnessReadiness(projectId, play.repository === "tests", play.model);
  // When only the play's own model can't run, the run is seeded from where another would land, to pick one there.
  const others = useHarnessReadiness(projectId, play.repository === "tests");
  const refused = readiness && readiness.state !== "ready" && !canOpenRun(readiness) && others && canOpenRun(others) ? readiness : undefined;
  const landing = refused ? others : readiness;
  const ownRefusal = refused && (refused.passedOver?.length ? `${passOverLines(refused.passedOver)}.` : refused.message);
  const isPending = canReadMemories === undefined || (canReadMemories && memories.isPending) || choices.isPending || landing === undefined || others === undefined;
  const error = memories.error ?? choices.error;
  const ready = landing?.state === "ready" ? landing : undefined;
  const resolvedHarness = {
    computer_id: ready?.computerId ?? "",
    provider: ready?.provider ?? "",
    model: ready?.model ?? "",
    model_options: ready?.modelOptions ?? [],
  };
  // Where the run would land now, from the person's computers in order (ADR 0165).
  const where = { computer_id: resolvedHarness.computer_id, harness_project_id: ready?.harnessProjectId ?? "" };

  return (
    <div className="space-y-5">
      {isPending && <LoadingDisplay label="Loading choices…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load the run choices." />}
      {(play.builtin_key === "clarify" || play.builtin_key === "update-doc") && targetType === "doc" && <UnansweredQuestionsSignal docId={targetId} />}
      {(canReadMemories === false || memories.data) && choices.data && landing && others && (
        <PlayRunForm
          play={play}
          projectId={projectId}
          targetType={targetType}
          targetId={targetId}
          deployId={deployId}
          memories={memories.data}
          choices={choices.data}
          resolvedHarness={resolvedHarness}
          where={where}
          passedOver={ready?.passedOver ?? []}
          ownRefusal={ownRefusal}
          mustPick={landing.state === "needs_location"}
          instructions={instructions}
          askWhere={askWhere}
          onDone={onDone}
        />
      )}
    </div>
  );
};

// The content unmounts on close, so every open re-reads the caller's latest choices.
export const PlayRunDialog = ({ play, projectId, targetType, targetId, deployId, open, onClose, instructions = "", askWhere = false }: PlayRunDialogProps) => (
  <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
    <DialogContent className="gap-5 sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{play.label}</DialogTitle>
        <DialogDescription>
          {play.description !== "" && `${play.description.replace(/\.+$/, "")}. `}Runs on your paired harness as you.
        </DialogDescription>
      </DialogHeader>
      <PlayRunDialogBody
        play={play}
        projectId={projectId}
        targetType={targetType}
        targetId={targetId}
        deployId={deployId}
        instructions={instructions}
        askWhere={askWhere}
        onDone={onClose}
      />
    </DialogContent>
  </Dialog>
);
