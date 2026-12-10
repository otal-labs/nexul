import { ChevronRight, CircleX } from "lucide-react";
import type { ReactNode } from "react";

import { errorMessage } from "@/api/client";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { useAttachmentTrace } from "@/hooks/AttachmentHooks";

const TraceSteps = ({ src }: { src: string }) => {
  const { data, error, isPending } = useAttachmentTrace(src);
  if (isPending) return <p className="text-xs text-muted-foreground">Reading the trace…</p>;
  if (error) return <p className="text-xs text-muted-foreground">{errorMessage(error)}</p>;
  if (data.steps.length === 0) return <p className="text-xs text-muted-foreground">The trace recorded no steps.</p>;
  return (
    <ol className="max-h-72 divide-y divide-border overflow-y-auto rounded-md border border-border bg-surface-2 font-mono text-xs">
      {data.steps.map((step, i) => (
        <li key={i} className="flex gap-2 px-2.5 py-1">
          <span className="w-6 shrink-0 text-right text-muted-foreground tabular-nums">{i + 1}</span>
          <span className="min-w-0 flex-1 break-words">
            {step.title}
            {step.error && (
              <span className="mt-0.5 flex items-start gap-1 text-destructive">
                <CircleX className="mt-0.5 size-3 shrink-0" aria-hidden />
                {step.error}
              </span>
            )}
          </span>
        </li>
      ))}
      {data.truncated && <li className="px-2.5 py-1 text-muted-foreground">Later steps left out</li>}
    </ol>
  );
};

// A trace's steps load only when opened, and show as text: the zip itself is only ever downloaded.
export const MessageTrace = ({ src, children }: { src: string; children: ReactNode }) => (
  <Collapsible className="space-y-1.5">
    <span className="inline-flex max-w-full items-center gap-1.5">
      {children}
      <CollapsibleTrigger className="group inline-flex h-7 items-center gap-1 rounded-md px-1.5 text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:bg-muted/50 hover:text-foreground">
        <ChevronRight className="size-3.5 transition-transform duration-150 ease-standard group-data-[state=open]:rotate-90" aria-hidden />
        Steps
      </CollapsibleTrigger>
    </span>
    <CollapsibleContent>
      <TraceSteps src={src} />
    </CollapsibleContent>
  </Collapsible>
);
