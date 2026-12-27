import { useState, Fragment, type ReactNode } from "react";
import { ArrowRightIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { useListSharedComputers } from "@/hooks/ComputerHooks";
import { useListComputers } from "@/hooks/PairingHooks";
import { useFetchProjectLinks, useProjectPlacement } from "@/hooks/PairingProjectHooks";
import { useFetchWorkspacePlays } from "@/hooks/PlayHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { passOverLines, type PlacementAnswer, type PlacementAsk, type PassOver } from "@/models/Pairing";
import type { WorkspacePlay } from "@/models/Play";
import { sharedComputerName } from "@/models/SharedComputer";

const WHY: Partial<Record<PassOver["why"], string>> = {
  offline: "offline",
  expired_token: "pairing expired",
  setup_required: "setup needed",
  no_model: "no model",
  no_checkout: "no checkout",
  ambiguous_checkout: "several checkouts",
  clone_failed: "clone failed",
  no_chat_folder: "no chat folder",
  full: "full",
  no_plays: "takes no plays",
  no_auto_plays: "takes no auto plays",
  no_run_token: "needs an update",
};

const Host = ({ children }: { children: ReactNode }) => <span className="font-mono font-medium">{children}</span>;

const joined = (names: string[]) =>
  names.map((name, i) => (
    <Fragment key={name}>
      {i > 0 && (i === names.length - 1 ? " and " : ", ")}
      <Host>{name}</Host>
    </Fragment>
  ));

interface PlacementSummaryProps {
  count: number;
  computer: string;
  passed: PassOver[];
  // Computers of yours the project's own list leaves out.
  outside?: string[];
}

const clause = (names: string[], one: string, many = one) => (
  <>
    {joined(names)} {names.length > 1 ? "are" : "is"} {names.length > 1 ? many : one}
  </>
);

// Every play landing on one computer: "All 11 plays go to mini. mint and xps are offline; desk is not in this project's computers."
const PlacementSummary = ({ count, computer, passed, outside = [] }: PlacementSummaryProps) => {
  const entries = [...new Map(passed.map((p) => [`${p.computer_id}:${p.why}`, p])).values()];
  const byReason = new Map<string, string[]>();
  for (const p of entries) byReason.set(WHY[p.why] ?? p.text, [...(byReason.get(WHY[p.why] ?? p.text) ?? []), p.name]);
  const parts = [...byReason.entries()].map(([reason, names]) => <Fragment key={reason}>{clause(names, reason)}</Fragment>);
  if (outside.length > 0) parts.push(<Fragment key="outside">{clause(outside, "not in this project's computers")}</Fragment>);

  return (
    <p className="text-sm text-pretty">
      {count === 1 ? "The play goes" : `All ${count} plays go`} to <Host>{computer}</Host>.
      {parts.length > 0 && (
        <>
          {" "}
          {parts.map((part, i) => (
            <Fragment key={i}>
              {i > 0 && "; "}
              {part}
            </Fragment>
          ))}
          .
        </>
      )}
    </p>
  );
};

// Past this many, the rest wait behind Show more, so a long list of plays never buries the settings above it.
const SHOWN = 5;

interface PlacedPlay {
  play: WorkspacePlay;
  answer: PlacementAnswer;
}

type NameOf = (computerId: string) => string;

// One play and the computer that would take its run now, with who it passed over first.
const PlacementRow = ({ play, answer, nameOf }: PlacedPlay & { nameOf: NameOf }) => (
  <li className="space-y-0.5 px-3 py-2 text-sm">
    <div className="flex min-w-0 items-baseline gap-2">
      <span className="min-w-0 truncate">{play.label}</span>
      <ArrowRightIcon aria-hidden className="size-3 shrink-0 translate-y-0.5 text-muted-foreground" />
      {answer.computer_id && <span className="shrink-0 font-mono font-medium">{nameOf(answer.computer_id)}</span>}
      {!answer.computer_id && <span className="shrink-0 text-muted-foreground">No computer can take it</span>}
    </div>
    {answer.passed_over.length > 0 && <p className="text-xs break-words text-muted-foreground">Passed over: {passOverLines(answer.passed_over)}</p>}
  </li>
);

const PlacementList = ({ placed, nameOf }: { placed: PlacedPlay[]; nameOf: NameOf }) => {
  const [all, setAll] = useState(false);
  const shown = all ? placed : placed.slice(0, SHOWN);
  const hidden = placed.length - shown.length;

  return (
    <div className="space-y-2">
      <ul className="divide-y divide-border rounded-md border border-border">
        {shown.map(({ play, answer }) => (
          <PlacementRow key={play.id} play={play} answer={answer} nameOf={nameOf} />
        ))}
      </ul>
      {hidden > 0 && (
        <Button type="button" variant="ghost" size="sm" onClick={() => setAll(true)}>
          Show {hidden} more
        </Button>
      )}
    </div>
  );
};

interface AskGroup {
  key: string;
  ask: PlacementAsk;
  plays: WorkspacePlay[];
}

// The plays that run in this project, grouped by the labels they need and their own model, so plays asking alike share one answer.
const byAsk = (plays: WorkspacePlay[], projectId: string): AskGroup[] => {
  const groups = new Map<string, AskGroup>();
  for (const play of plays) {
    if (!play.enabled || play.excluded_project_ids.includes(projectId)) continue;
    const ask = { needs: [...(play.needs ?? [])].sort(), provider: play.model?.provider ?? "", model: play.model?.model ?? "" };
    const key = [ask.needs.join(","), ask.provider, ask.model].join("\n");
    groups.set(key, { key, ask, plays: [...(groups.get(key)?.plays ?? []), play] });
  }
  return [...groups.values()].sort((a, b) => (a.key < b.key ? -1 : 1));
};

// Where each of this project's plays would land for you now, and why the computers before it can't take it (spec decision 7).
export const ProjectPlaysPlacement = ({ projectId }: { projectId: string }) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: plays } = useFetchWorkspacePlays(workspaceId);
  const groups = byAsk(plays ?? [], projectId);
  const { data: answers, error, isPending } = useProjectPlacement(projectId, groups.map((group) => group.ask));
  const { data: own } = useListComputers();
  const { data: shared } = useListSharedComputers();
  const { data: links } = useFetchProjectLinks();
  const nameOf = (id: string) => {
    const computer = [...(own ?? []), ...(shared ?? [])].find((c) => c.id === id);
    return computer ? sharedComputerName(computer) : "A computer you can't see";
  };

  const placed: PlacedPlay[] = (answers ?? []).flatMap((answer, i) => (groups[i]?.plays ?? []).map((play) => ({ play, answer })));
  const first = placed[0]?.answer.computer_id;
  const together = !!first && placed.every((p) => p.answer.computer_id === first);
  // Computers of yours that the project's own list leaves out, which no run here tries.
  const listed = links?.find((l) => l.project_id === projectId)?.computers ?? [];
  const passedIds = new Set(placed.flatMap((p) => p.answer.passed_over.map((o) => o.computer_id)));
  const outside = listed.length === 0 ? [] : (own ?? []).filter((c) => !c.unfinished && c.id !== first && !listed.includes(c.id) && !passedIds.has(c.id)).map((c) => c.name);

  return (
    groups.length > 0 && (
      <section aria-labelledby="plays-land" className="space-y-2 py-3">
        <h3 id="plays-land" className="text-xs font-medium text-muted-foreground">
          Where its plays land now
        </h3>
        {isPending && <LoadingDisplay className="justify-start" />}
        {error && <ErrorDisplay error={error} />}
        {answers && together && <PlacementSummary count={placed.length} computer={nameOf(first)} passed={placed.flatMap((p) => p.answer.passed_over)} outside={outside} />}
        {answers && !together && <PlacementList placed={placed} nameOf={nameOf} />}
      </section>
    )
  );
};
