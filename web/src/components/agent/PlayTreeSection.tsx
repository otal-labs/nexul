import { useState } from "react";

import { PLAY_STAGE_LABELS } from "@nexul/client-core/plays";

import { AutoPlayBranch, NewAutoPlayBranch } from "@/components/agent/AutoPlayBranch";
import { PlayEditor } from "@/components/agent/PlayEditor";
import { PlayQueueNowLine } from "@/components/autoplay/PlayQueueNowLine";
import { PlayHistoryDialog } from "@/components/play/PlayHistoryDialog";
import { CurrentRowEdge, currentRowFillClass } from "@/components/CurrentRow";
import { RowContextMenu } from "@/components/listpane/RowContextMenu";
import { lastRunDate } from "@/components/agent/lastRunDate";
import { RowChevron } from "@/components/agent/RowChevron";
import { stopRowClick, treeRowClass } from "@/components/agent/treeRow";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useUpdatePlay } from "@/hooks/PlayHooks";
import { useOpenRow } from "@/hooks/useOpenRow";
import { usePlayMenu } from "@/hooks/usePlayMenu";
import { SUMMARISE_CALL_KEY, type WorkspacePlay, playToFormData } from "@/models/Play";
import { cn } from "@/lib/utils";

interface PlayEnabledSwitchProps {
  play: WorkspacePlay;
}

// Saves at once with the play's other values as they are, so a play's on or off never waits for its editor; the list
// says whether the viewer may edit it, so no row asks the server on its own.
const PlayEnabledSwitch = ({ play }: PlayEnabledSwitchProps) => {
  const update = useUpdatePlay(play.workspace_id);

  return (
    <ActionSwitch
      permission="plays:write"
      answer={{ allowed: play.can_write, source: { sentence: "", kind: "role" } }}
      verb="edit plays"
      aria-label={`Turn ${play.label} on or off`}
      checked={play.enabled}
      disabled={update.isPending}
      onCheckedChange={(enabled) => update.mutate({ playId: play.id, input: { ...playToFormData(play), enabled } })}
    />
  );
};

interface PlayTreeRowProps {
  play: WorkspacePlay;
  open: boolean;
  onHistory: () => void;
}

// Where a play's button is: on a ticket in its stage, on a doc, or on the project's Interview page; a stack play has no button, it runs on stack events.
const whereOf = (play: WorkspacePlay) => {
  if (play.type === "ticket") return play.show_when_stage ? `Button on tickets in ${PLAY_STAGE_LABELS[play.show_when_stage]}` : "Button on tickets";
  if (play.builtin_key === SUMMARISE_CALL_KEY) return "When a call's notes end, and on its transcript";
  if (play.type === "doc") return "Button on docs";
  if (play.type === "interview") return "On the Interview page";
  return "No button, runs on stack events";
};

// Says where the play runs from before its description.
const lineOf = (play: WorkspacePlay) => {
  const description = play.description.trim();
  const where = whereOf(play);
  return description && where ? `${where} · ${description}` : where || description;
};

// One play: its name over one muted line, its runs in 7 days, its last run and its switch; the whole row opens its settings.
const PlayTreeRow = ({ play, open, onHistory }: PlayTreeRowProps) => {
  const { toggle, setOpen } = useOpenRow();
  const menu = { ...usePlayMenu(play, onHistory), onEdit: () => setOpen(play.id) };

  return (
    <RowContextMenu menu={menu}>
      <div onClick={() => toggle(play.id)} className={cn(treeRowClass, "py-2.5 pl-3", open && currentRowFillClass)}>
        {open && <CurrentRowEdge />}
        <button type="button" aria-expanded={open} className="inset-focus flex min-w-0 items-start gap-1.5 rounded-md py-0.5 text-left">
          <RowChevron open={open} className="mt-0.5" />
          <span className="min-w-0">
            <span className={cn("block truncate text-sm font-medium", !play.enabled && "text-muted-foreground")}>{play.label}</span>
            <span className="line-clamp-2 text-xs text-muted-foreground">{lineOf(play)}</span>
          </span>
        </button>
        <span className={cn("hidden text-right font-mono text-sm tabular-nums lg:block", play.runs_7d === 0 ? "text-muted-foreground" : "text-foreground")}>{play.runs_7d}</span>
        <span className="hidden text-right font-mono text-xs text-muted-foreground tabular-nums sm:block">{play.last_run ? lastRunDate(play.last_run.started_at) : "—"}</span>
        <span onClick={stopRowClick} className="flex justify-end">
          <PlayEnabledSwitch play={play} />
        </span>
      </div>
    </RowContextMenu>
  );
};

// One play and its branch: the play's row, then its settings when it is open, then a row per auto play and the way to add one; an interview play has no branch.
export const PlayTreeSection = ({ play }: { play: WorkspacePlay }) => {
  const { open, setOpen } = useOpenRow();
  const can = useAreaAccess();
  const [historyOpen, setHistoryOpen] = useState(false);
  const branch = play.type !== "interview" && !!can?.("autoPlays");
  const autoPlays = play.auto_plays;

  return (
    <section aria-label={play.label} className="group/play relative">
      {open === play.id && <span aria-hidden className="pointer-events-none absolute inset-y-0 left-0 z-10 w-0.5 bg-brand" />}
      <PlayTreeRow play={play} open={open === play.id} onHistory={() => setHistoryOpen(true)} />
      {open === play.id && <PlayEditor key={play.id} play={play} onClose={() => setOpen("")} onHistory={() => setHistoryOpen(true)} />}
      {branch && autoPlays?.map((autoPlay) => <AutoPlayBranch key={autoPlay.id} play={play} autoPlay={autoPlay} open={open === autoPlay.id} />)}
      {branch && autoPlays && <NewAutoPlayBranch play={play} shown={open === play.id || autoPlays.length === 0} />}
      {branch && (
        <div className="bg-surface-2 py-2 pl-12 empty:hidden">
          <PlayQueueNowLine play={play} />
        </div>
      )}
      {historyOpen && <PlayHistoryDialog playId={play.id} name={play.label} onClose={() => setHistoryOpen(false)} />}
    </section>
  );
};
