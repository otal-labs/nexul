import { useState, type ReactNode } from "react";

import { InlineSelect } from "@/components/autoplay/ComposerControls";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchHistory } from "@/hooks/HistoryHooks";
import { useFetchPlayCase, useRunCase } from "@/hooks/PlayCaseHooks";
import { playHistoryUrl } from "@/hooks/PlayHistoryHooks";
import type { PlayCase, PlayCaseDetail } from "@/models/PlayCase";

interface RunCaseDialogProps {
  playCase: PlayCase;
  onClose: () => void;
}

const NOTHING = "none";

const Handed = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="grid gap-1.5">
    <h3 className="text-xs text-muted-foreground">{title}</h3>
    {children}
  </section>
);

const Verbatim = ({ children }: { children: string }) => (
  <pre className="technical rounded-md bg-surface-2 px-3 py-2 whitespace-pre-wrap [overflow-wrap:anywhere]">{children}</pre>
);

// Everything the agent is given that isn't the play's own text, each with whose words it is.
const CaseHanded = ({ detail }: { detail: PlayCaseDetail }) => {
  const { handed } = detail;
  const inputs = Object.entries(handed.inputs);
  return (
    <>
      {handed.custom_instructions !== "" && (
        <Handed title={`Instructions ${handed.told_by} gave the saved run`}>
          <Verbatim>{handed.custom_instructions}</Verbatim>
        </Handed>
      )}
      {inputs.length > 0 && (
        <Handed title="Inputs of the saved run">
          <Verbatim>{inputs.map(([name, value]) => `${name}: ${value}`).join("\n")}</Verbatim>
        </Handed>
      )}
      <Handed title={handed.stranger ? "The ticket, written by a stranger" : "The ticket"}>
        <Verbatim>{[detail.title, handed.body].filter((part) => part !== "").join("\n\n")}</Verbatim>
      </Handed>
      {handed.memories.length > 0 && (
        <Handed title="Memories it is told to read">
          <p className="[overflow-wrap:anywhere]">{handed.memories.join(", ")}</p>
        </Handed>
      )}
    </>
  );
};

// Says how many agent runs a press starts, what each is given and from which commit, and the command that then runs on
// the person's computer, before they press.
export const RunCaseDialog = ({ playCase, onClose }: RunCaseDialogProps) => {
  const { data: history, error: historyError } = useFetchHistory(playHistoryUrl(playCase.play_id));
  const { data: detail, error: detailError } = useFetchPlayCase(playCase.id);
  const run = useRunCase(playCase.id);
  const [picked, setPicked] = useState<string | null>(null);
  const error = historyError ?? detailError;
  const [current, ...older] = history?.versions ?? [];
  const against = picked ?? (older[0] ? String(older[0].version) : NOTHING);
  const versions = current && detail ? [...(against === NOTHING ? [] : [Number(against)]), current.version] : [];
  const count = versions.length === 1 ? "1 agent run" : `${versions.length} agent runs`;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[85vh] flex-col sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Run {playCase.ticket_key}</DialogTitle>
          <DialogDescription>Tries the play's saved instructions on this case, on your own computer and with your tokens.</DialogDescription>
        </DialogHeader>
        {!error && versions.length === 0 && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} title="Couldn't load the case." />}
        {current && detail && (
          <div className="-mx-1 grid min-h-0 flex-1 content-start gap-4 overflow-y-auto px-1 text-sm" tabIndex={0} role="region" aria-label="What the agent is given">
            <div className="flex flex-wrap items-center gap-2">
              <span>
                Version <span className="font-mono">{current.version}</span>, the current one, against
              </span>
              <InlineSelect
                label="Compare with"
                value={against}
                options={[{ value: NOTHING, label: "nothing" }, ...older.map((v) => ({ value: String(v.version), label: `version ${v.version}` }))]}
                onChange={setPicked}
              />
            </div>
            <p>
              Starts <strong className="font-medium">{count}</strong>, each in a fresh checkout of {detail.base_commit === "" && "the commit your project folder is on as you press"}
              {detail.base_commit !== "" && (
                <>
                  commit <span className="font-mono [overflow-wrap:anywhere]">{detail.base_commit}</span>
                </>
              )}
              . Uncommitted changes stay out.
            </p>
            <Handed title="This command then runs there and decides pass or fail">
              <Verbatim>{detail.check}</Verbatim>
            </Handed>
            <CaseHanded detail={detail} />
          </div>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={versions.length === 0} loading={run.isPending} onClick={() => detail && run.mutate({ versions, shown: detail.shown }, { onSuccess: onClose })}>
            {versions.length === 0 ? "Start" : `Start ${count}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
