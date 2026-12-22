import { formatDurationMs } from "@nexul/client-core/duration";

import { AutomationRunLogView } from "@/components/automation/AutomationRunLogView";
import { AutomationRunOutcomeBadge } from "@/components/automation/AutomationRunOutcomeBadge";
import { EmptyRow } from "@/components/EmptyRow";
import { cn } from "@/lib/utils";
import { dryRunBody, dryRunCallIcons, dryRunCallNote, type AutomationDryRun, type AutomationDryRunCall } from "@/models/AutomationDryRun";

const CallRow = ({ call }: { call: AutomationDryRunCall }) => {
  const Icon = dryRunCallIcons[call.kind];
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 px-3 py-2 text-xs">
      <Icon aria-hidden className="mt-0.5 size-3.5 text-muted-foreground" />
      <div className="min-w-0 space-y-0.5">
        <p className="font-mono [overflow-wrap:anywhere]">
          {call.method} <span className="text-muted-foreground">{call.target}</span>
        </p>
        <p className={cn("text-muted-foreground", call.out_of_scope && "text-warning")}>{dryRunCallNote(call)}</p>
        {call.body && (
          <details>
            <summary className="inset-focus w-fit cursor-pointer rounded-sm py-1 text-muted-foreground hover:text-foreground">Body</summary>
            <pre className="mt-1 max-h-60 overflow-auto rounded-md border border-border bg-surface-2 p-2 font-mono leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]">
              {dryRunBody(call.body)}
            </pre>
          </details>
        )}
      </div>
    </li>
  );
};

// How the handler ended, then every call it made in order, then its logs.
export const AutomationDryRunResult = ({ run }: { run: AutomationDryRun }) => (
  <section aria-label="Dry run result" className="space-y-4 border-t border-border pt-4">
    <p className="flex flex-wrap items-center gap-3 text-sm">
      <AutomationRunOutcomeBadge outcome={run.outcome} />
      <span className="font-mono text-xs text-muted-foreground tabular-nums">{formatDurationMs(run.duration_ms)}</span>
      {run.returned !== undefined && <span className="min-w-0 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">returned {run.returned}</span>}
    </p>
    {run.error && (
      <p className="rounded-r-md border-l-2 border-destructive bg-destructive/5 px-3 py-2 font-mono text-xs whitespace-pre-wrap break-words">{run.error}</p>
    )}
    <section aria-label="Calls" className="space-y-2">
      <h3 className="text-sm font-medium">Calls</h3>
      {run.calls.length === 0 && <EmptyRow flush>The code called nothing.</EmptyRow>}
      {run.calls.length > 0 && (
        <ol className="divide-y divide-border rounded-md border border-border">
          {run.calls.map((call, index) => (
            <CallRow key={index} call={call} />
          ))}
        </ol>
      )}
    </section>
    <AutomationRunLogView logs={run.logs} />
    {run.truncated && <p className="text-xs text-muted-foreground">It called or logged more than is shown.</p>}
  </section>
);
