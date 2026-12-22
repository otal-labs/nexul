import { formatElapsed } from "@nexul/client-core/agentSteps";
import { personLabel } from "@nexul/client-core/person";
import { isTrailActive, type TrailState, WAITS_ITS_TURN, waitsItsTurn } from "@nexul/client-core/trail";

import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { TrailDetailBody } from "@/components/play/TrailDetailBody";
import { TrailStateIcon } from "@/components/play/TrailStateIcon";
import { useFetchTrail, useLiveTrailQuestion, useLiveTrailState } from "@/hooks/TrailHooks";
import { QuestionDockContext } from "@/hooks/useQuestionDock";
import { useElapsedSeconds } from "@/hooks/useElapsedSeconds";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import type { Trail, TrailQuestion } from "@/models/Trail";
import { formatClockTime, formatShortDate } from "@/utils/TimeUtility";

interface TrailHeadlineProps {
  trail: Trail;
}

const VIA_WORDS: Record<Exclude<Trail["via"], "automation">, string> = { web: "from the web", mcp: "over MCP", mention: "from a mention" };

const stateWords = (state: TrailState, seconds: number, question: TrailQuestion | null) => {
  const took = formatElapsed(seconds);
  if (waitsItsTurn(state, question)) return { word: WAITS_ITS_TURN, time: "" };
  if (state === "starting") return { word: "Starting for", time: took };
  if (state === "running") return { word: "Running for", time: took };
  if (state === "waiting") return { word: "Waiting for an answer", time: "" };
  if (state === "done") return { word: "Done in", time: took };
  if (state === "failed") return { word: "Failed after", time: took };
  return { word: "Interrupted after", time: took };
};

// The dialog's meta line: how the run stands and for how long, then who started it, from where and when.
export const TrailHeadline = ({ trail }: TrailHeadlineProps) => {
  const state = useLiveTrailState(trail);
  const question = useLiveTrailQuestion(trail);
  const lookup = usePersonLookup(trail.workspace_id);
  const started = Date.parse(trail.started_at);
  const elapsed = useElapsedSeconds(started, isTrailActive(state));
  const seconds = trail.ended_at ? Math.max(0, Math.round((Date.parse(trail.ended_at) - started) / 1_000)) : elapsed;
  const { word, time } = stateWords(state, seconds, question);

  return (
    <DialogDescription className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
      <span className="inline-flex items-center gap-1.5 text-foreground">
        <TrailStateIcon state={state} />
        <span className="tabular-nums">{time ? `${word} ${time}` : word}</span>
      </span>
      {trail.via === "automation" && <span>Started by an automation</span>}
      {trail.via !== "automation" && (
        <span>
          Started by {personLabel(lookup(trail.starter_id))} {VIA_WORDS[trail.via]}
        </span>
      )}
      <time dateTime={trail.started_at} className="font-mono tabular-nums">
        {formatShortDate(trail.started_at)} {formatClockTime(trail.started_at)}
      </time>
    </DialogDescription>
  );
};

interface TrailDetailProps {
  trailId: string | null;
  onClose: () => void;
}

// A large centred dialog: the run's state and facts up top, the transcript taking the rest of the height and scrolling inside.
export const TrailDetail = ({ trailId, onClose }: TrailDetailProps) => {
  const { data: trail, error, isPending } = useFetchTrail(trailId);

  return (
    <Dialog open={trailId !== null} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="flex h-[85vh] max-h-[85vh] flex-col gap-0 p-0 sm:max-w-[min(56rem,calc(100%-4rem))]">
        <DialogHeader className="gap-2 px-6 pt-6 pb-5">
          <DialogTitle>{trail?.play_label ?? "Play run"}</DialogTitle>
          {trail && <TrailHeadline trail={trail} />}
          {!trail && <DialogDescription className="sr-only">The run's state, where it ran and every step the Agent took.</DialogDescription>}
        </DialogHeader>
        {trailId !== null && isPending && <LoadingDisplay label="Loading the run…" />}
        {error && <ErrorDisplay error={error} title="Couldn't load the run." />}
        {/* A run opened from a thread answers its question here, not in the thread's composer behind the dialog. */}
        {trail && (
          <QuestionDockContext value={null}>
            <TrailDetailBody trail={trail} />
          </QuestionDockContext>
        )}
      </DialogContent>
    </Dialog>
  );
};
