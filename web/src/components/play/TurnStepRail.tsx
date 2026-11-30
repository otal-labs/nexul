import type { ReactNode } from "react";

import { groupSteps, listedAct, type StepGroup, isFailedStep, stepAct, stepPhrase } from "@nexul/client-core/agentSteps";

import { TurnStepList } from "@/components/play/TurnStepList";
import { StepStatusMark } from "@/components/play/StepStatusMark";
import { TurnStepIcon } from "@/components/play/TurnStepIcon";
import { TrailStepDetail } from "@/components/play/TrailStepDetail";
import type { ActivityEntry } from "@/models/Trail";
import { cn } from "@/lib/utils";

interface StepDetailDisclosureProps {
  detail: string;
  at: string;
  children: ReactNode;
}

// A step's line that opens to when it happened, its arguments and its result.
const StepDetailDisclosure = ({ detail, at, children }: StepDetailDisclosureProps) => (
  <details>
    <summary className="cursor-pointer list-none rounded-md [&::-webkit-details-marker]:hidden">{children}</summary>
    <TrailStepDetail detail={detail} at={at} />
  </details>
);

interface TurnStepLineProps {
  entry: ActivityEntry;
  live: boolean;
  root: string | null;
}

// A lone command or any other tool as one row, its icon, verb and mono name, opening to its detail; the Agent's own
// sentence reads whole as plain text.
const TurnStepLine = ({ entry, live, root }: TurnStepLineProps) => {
  const { verb, object } = stepPhrase(entry, live, root);
  const said = verb === "";
  const line = (
    <span className="flex min-w-0 items-center gap-2 text-row leading-5">
      <TurnStepIcon act={stepAct(entry)} tool={entry.tool} />
      <span className="shrink-0 text-muted-foreground">{verb}</span>
      <span className="min-w-0 truncate font-mono text-xs leading-5 text-foreground/80" title={object}>
        {object}
      </span>
      <StepStatusMark live={live} failed={isFailedStep(entry)} />
    </span>
  );
  return (
    <div>
      {said && <p className="text-sm break-words whitespace-pre-wrap text-foreground/85">{entry.kind === "text" && entry.detail ? entry.detail : object}</p>}
      {!said && !entry.detail && line}
      {!said && entry.detail && (
        <StepDetailDisclosure detail={entry.detail} at={entry.at}>
          {line}
        </StepDetailDisclosure>
      )}
    </div>
  );
};

interface TurnStepGroupProps {
  group: StepGroup<ActivityEntry>;
  // live is the unanswered call of a running turn, the one step that spins.
  live: ActivityEntry | undefined;
  // root is the run's directory, cut from the front of its commands.
  root: string | null;
  // entrance settles the group in as it arrives; off when a finished turn is opened.
  entrance: boolean;
}

const TurnStepGroup = ({ group, live, root, entrance }: TurnStepGroupProps) => {
  const first = group.entries[0];
  const listed = listedAct(group);
  return (
    <li className={cn("list-none", entrance && "settle-in")}>
      {listed !== null && <TurnStepList act={listed} entries={group.entries} live={live} root={root} />}
      {listed === null && first && <TurnStepLine entry={first} live={first === live} root={root} />}
    </li>
  );
};

interface TurnStepRailProps {
  entries: ActivityEntry[];
  live: ActivityEntry | undefined;
  root: string | null;
  entrance: boolean;
}

// A run's steps hung off a hairline rule, neighbouring reads, edits and commands under one count.
export const TurnStepRail = ({ entries, live, root, entrance }: TurnStepRailProps) => (
  <ul className="mt-1 mb-1 ml-[7px] flex flex-col gap-1.5 border-l border-border py-0.5 pl-4">
    {groupSteps(entries).map((group, i) => (
      <TurnStepGroup key={`${group.act}-${i}`} group={group} live={live} root={root} entrance={entrance} />
    ))}
  </ul>
);
