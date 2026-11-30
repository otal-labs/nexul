import { useState } from "react";

import { groupHeadline, isFailedStep, stepAct, stepPhrase, type ListedAct } from "@nexul/client-core/agentSteps";

import { TrailStepDetail } from "@/components/play/TrailStepDetail";
import { TurnStepIcon } from "@/components/play/TurnStepIcon";
import { StepStatusMark } from "@/components/play/StepStatusMark";
import type { ActivityEntry } from "@/models/Trail";
import { cn } from "@/lib/utils";

interface TurnStepNameProps {
  label: string;
  live: boolean;
  failed: boolean;
  open: boolean;
  // onToggle is absent for a step with no detail to show.
  onToggle: (() => void) | undefined;
}

// One file, search or command of a listed group, a button when its step has detail to open.
const TurnStepName = ({ label, live, failed, open, onToggle }: TurnStepNameProps) => (
  <li className="inline-flex max-w-full min-w-0 items-center gap-1.5">
    {!onToggle && <span className={cn("truncate", failed && "text-destructive")}>{label}</span>}
    {onToggle && (
      <button
        type="button"
        aria-expanded={open}
        onClick={onToggle}
        title={label}
        className={cn(
          "truncate rounded-sm text-left transition-colors duration-150 ease-standard hover:text-foreground",
          open && "text-foreground",
          failed && "text-destructive",
        )}
      >
        {label}
      </button>
    )}
    <StepStatusMark live={live} failed={failed} />
  </li>
);

interface TurnStepListProps {
  act: ListedAct;
  entries: ActivityEntry[];
  live: ActivityEntry | undefined;
  root: string | null;
  // bare leaves the count out where the line that opened the list already says it.
  bare?: boolean;
}

// A search reads as its quoted pattern, a file as its name alone, a command as commandText reads it.
const nameOf = (entry: ActivityEntry, root: string | null): string => {
  const { verb, object } = stepPhrase(entry, false, root);
  if (stepAct(entry) === "explore" && verb.startsWith("Searched")) return `“${object}”`;
  return object;
};

// Neighbouring reads, searches, edits or commands as one line saying how many, over their names: files side by side,
// commands one to a line; a name opens its step's detail under them.
export const TurnStepList = ({ act, entries, live, root, bare = false }: TurnStepListProps) => {
  const [openAt, setOpenAt] = useState<number | null>(null);
  const opened = openAt === null ? undefined : entries[openAt];
  const running = live !== undefined && entries.includes(live);
  return (
    <div className="text-row leading-5">
      {!bare && (
        <p className="flex items-center gap-2 text-muted-foreground">
          <TurnStepIcon act={act} tool={undefined} />
          {groupHeadline(act, entries, running)}
        </p>
      )}
      <ul className={cn("pl-[22px] font-mono text-xs leading-5 text-foreground/80", act === "command" ? "flex flex-col" : "flex flex-wrap items-center gap-x-2.5")}>
        {entries.map((entry, i) => (
          <TurnStepName
            key={`${entry.call_id || entry.at}-${i}`}
            label={nameOf(entry, root)}
            live={entry === live}
            failed={isFailedStep(entry)}
            open={openAt === i}
            onToggle={entry.detail ? () => setOpenAt(openAt === i ? null : i) : undefined}
          />
        ))}
      </ul>
      {opened?.detail && (
        <div className="pl-[22px]">
          <TrailStepDetail detail={opened.detail} at={opened.at} />
        </div>
      )}
    </div>
  );
};
