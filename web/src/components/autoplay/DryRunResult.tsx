import { CircleCheckIcon, CircleDashedIcon, CircleMinusIcon, CircleXIcon, LoaderIcon, type LucideIcon } from "lucide-react";
import { Link } from "react-router";

import { waitingLines } from "@nexul/client-core/playQueue";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { dryRunSummary, type DryRun, type DryRunLine } from "@/models/DryRun";
import { cn } from "@/lib/utils";

interface LineLook {
  icon: LucideIcon;
  tone: string;
  word: string;
}

// What the queue would do with a ticket, in the sweep digest's icons and hues.
const lookOf = (line: DryRunLine): LineLook => {
  if (line.outcome === "start") return { icon: CircleCheckIcon, tone: "text-success", word: "Would start" };
  if (line.outcome === "wait") return { icon: LoaderIcon, tone: "text-muted-foreground", word: "Would wait" };
  if (line.outcome === "not_run") return { icon: CircleXIcon, tone: "text-warning", word: "Would not run" };
  if (line.outcome === "not_tried") return { icon: CircleDashedIcon, tone: "text-muted-foreground", word: "Matches" };
  if (line.outcome === "skip") return { icon: CircleMinusIcon, tone: "text-muted-foreground", word: "Would skip" };
  return { icon: CircleMinusIcon, tone: "text-muted-foreground", word: "Left out" };
};

// "as alice on Studio Mac; asks alice before stack_deploy, ticket_delete"
const startedDetail = (line: DryRunLine) => {
  const where = line.computer ? ` on ${line.computer}` : "";
  const asks = line.asks_before?.length ? `; asks ${line.person} before ${line.asks_before.join(", ")}` : "";
  const withheld = line.why ? `; ${line.why}` : "";
  return `as ${line.person}${where}${asks}${withheld}`;
};

const DryRunRow = ({ line }: { line: DryRunLine }) => {
  const wsPath = useWorkspacePath();
  const look = lookOf(line);
  const why = line.outcome === "wait" ? waitingLines({ status: "queued", reason: line.why, target_type: "ticket", waiting_on: line.waiting_on ?? [] }).join("; ") : line.why;
  const detail = line.outcome === "start" ? ` ${startedDetail(line)}` : why && `: ${why}`;
  return (
    <li className="flex items-start gap-3 border-t border-border py-2.5 first:border-t-0">
      <look.icon className={cn("mt-0.5 size-4 shrink-0", look.tone)} aria-hidden />
      <div className="min-w-0 flex-1 space-y-0.5">
        <Link to={wsPath(`/tickets/${line.key}`)} className="flex min-w-0 items-baseline gap-2 text-row hover:underline">
          <span className="technical shrink-0 text-xs text-muted-foreground">{line.key}</span>
          <span className="truncate text-foreground" title={line.title}>
            {line.title || line.key}
          </span>
        </Link>
        <p className="text-xs text-pretty text-muted-foreground [overflow-wrap:anywhere]">
          <span className="text-foreground">{look.word}</span>
          {detail}
        </p>
        {line.prompt && (
          <details className="text-xs">
            <summary className="inset-focus w-fit cursor-pointer rounded-sm py-1 text-muted-foreground hover:text-foreground">Prompt</summary>
            <pre className="mt-1 max-h-72 overflow-auto rounded-md border border-border bg-background p-2 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap text-foreground">
              {line.prompt}
            </pre>
          </details>
        )}
      </div>
    </li>
  );
};

// A Test's answer above the editor's foot: the tickets it would take with what the queue would do, then the rest.
export const DryRunResult = ({ run }: { run: DryRun }) => {
  const taken = run.lines.filter((l) => l.in);
  const left = run.lines.filter((l) => !l.in);
  return (
    <section aria-label="Test result" className="space-y-2 border-t border-border py-3 @xl:pl-[9.5rem]">
      <p className="text-sm text-foreground">{dryRunSummary(run)} Nothing was saved or started.</p>
      {taken.length > 0 && (
        <ul>
          {taken.map((line) => (
            <DryRunRow key={line.ticket_id} line={line} />
          ))}
        </ul>
      )}
      {left.length > 0 && (
        <details>
          <summary className="inset-focus w-fit cursor-pointer rounded-sm py-1 text-xs text-muted-foreground hover:text-foreground">Left out ({left.length})</summary>
          <ul>
            {left.map((line) => (
              <DryRunRow key={line.ticket_id} line={line} />
            ))}
          </ul>
        </details>
      )}
    </section>
  );
};
