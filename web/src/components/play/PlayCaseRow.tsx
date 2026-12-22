import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { RunCaseDialog } from "@/components/play/RunCaseDialog";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { Button } from "@/components/ui/button";
import { useArchiveCase, useDeleteCase, useStopCaseRun } from "@/hooks/PlayCaseHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useEntityActions } from "@/hooks/useEntityActions";
import { caseRunTone, caseRunWord, isCaseRunOpen, type CaseRun, type PlayCase } from "@/models/PlayCase";
import { formatRelativeTime } from "@/utils/TimeUtility";

const CaseRunResult = ({ run }: { run: CaseRun }) => {
  const stop = useStopCaseRun();
  const open = isCaseRunOpen(run);
  return (
    <div className="min-w-0 flex-1 basis-56 space-y-1 rounded-md bg-card px-3 py-2 ring-1 ring-border">
      <div className="flex min-h-7 items-center gap-2 text-sm">
        <span className="font-mono text-xs text-muted-foreground">v{run.version}</span>
        <SettingsStatus tone={caseRunTone(run.state)}>{caseRunWord(run.state)}</SettingsStatus>
        <span className="flex-1" />
        {open && run.state !== "stopping" && (
          <Button type="button" variant="ghost" size="sm" className="h-7 text-xs" disabled={stop.isPending} onClick={() => stop.mutate(run.id)}>
            Stop
          </Button>
        )}
      </div>
      <p className="truncate text-xs text-muted-foreground" title={`${run.model} on ${run.computer}`}>
        {run.model} on {run.computer} · {formatRelativeTime(run.ended_at ?? run.created_at)}
      </p>
      {run.error !== "" && <p className="text-xs [overflow-wrap:anywhere]">{run.error}</p>}
      {run.output !== "" && (
        <details className="text-xs">
          <summary className="hit-area w-fit cursor-pointer text-muted-foreground hover:text-foreground">Test output</summary>
          <pre className="technical mt-1 max-h-40 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere]">{run.output}</pre>
        </details>
      )}
    </div>
  );
};

// One saved case: its ticket and check, then the last result of the old and the new text side by side.
export const PlayCaseRow = ({ playCase }: { playCase: PlayCase }) => {
  const [running, setRunning] = useState(false);
  const archive = useArchiveCase();
  const remove = useDeleteCase();
  const { open: confirm } = useConfirmationDialog();
  const answer = useEntityActions("play", playCase.play_id);
  const archived = playCase.archived_at !== null;
  const onDelete = async () => {
    const sure = await confirm({ title: `Delete the case ${playCase.ticket_key}?`, message: "Its copy of the ticket and its results go with it, and a run that is going is stopped.", confirmLabel: "Delete" });
    if (sure) remove.mutate(playCase.id);
  };

  return (
    <li className="space-y-2 border-t border-border py-3 first:border-t-0 first:pt-0">
      <div className="flex flex-wrap items-center gap-2">
        <p className="min-w-0 flex-1 basis-56 text-sm [overflow-wrap:anywhere]">
          <span className="font-mono text-xs text-muted-foreground">{playCase.ticket_key}</span> {playCase.title}
        </p>
        {!archived && (
          <ActionButton permission="plays:run" answer={answer("plays:run")} verb="run a case" type="button" variant="outline" size="sm" className="h-7 text-xs" disabled={playCase.runs.some(isCaseRunOpen)} onClick={() => setRunning(true)}>
            Run…
          </ActionButton>
        )}
        <ActionButton permission="plays:write" answer={answer("plays:write")} verb="archive a case" type="button" variant="ghost" size="sm" className="h-7 text-xs" disabled={archive.isPending} onClick={() => archive.mutate({ id: playCase.id, archived: !archived })}>
          {archived ? "Restore" : "Archive"}
        </ActionButton>
        <ActionButton permission="plays:write" answer={answer("plays:write")} verb="delete a case" type="button" variant="ghost" size="sm" className="h-7 text-xs" liveClassName="text-destructive hover:text-destructive" disabled={remove.isPending} onClick={() => void onDelete()}>
          Delete
        </ActionButton>
      </div>
      <p className="technical truncate text-muted-foreground" title={playCase.check}>
        {playCase.check}
        {playCase.base_commit !== "" && ` · from ${playCase.base_commit.slice(0, 9)}`}
      </p>
      {playCase.runs.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {playCase.runs.map((run) => (
            <CaseRunResult key={run.id} run={run} />
          ))}
        </div>
      )}
      {running && <RunCaseDialog playCase={playCase} onClose={() => setRunning(false)} />}
    </li>
  );
};
