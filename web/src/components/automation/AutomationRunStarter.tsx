import type { AutomationRun } from "@nexul/client-core/automationRun";

import { usePersonNamer } from "@/hooks/usePersonNamer";

interface AutomationRunStarterProps {
  startedBy: string;
  inputs: AutomationRun["inputs"];
}

// Who ran it by hand, and the values they gave.
export const AutomationRunStarter = ({ startedBy, inputs }: AutomationRunStarterProps) => {
  const nameOf = usePersonNamer();
  const values = Object.entries(inputs ?? {});
  return (
    <section aria-label="Run by hand" className="space-y-2 text-sm">
      <p className="text-muted-foreground">Started by {nameOf(startedBy)}</p>
      {values.length > 0 && (
        <dl className="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs">
          {values.map(([name, value]) => (
            <div key={name} className="contents">
              <dt className="truncate font-mono text-muted-foreground" title={name}>
                {name}
              </dt>
              <dd dir="auto" className="[overflow-wrap:anywhere]">
                {String(value)}
              </dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
};
