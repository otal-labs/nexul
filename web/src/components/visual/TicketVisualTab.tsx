import { VisualShotRow } from "@/components/visual/VisualShotRow";
import type { Ticket } from "@/models/Ticket";
import type { VisualCheck } from "@/models/VisualCheck";

interface TicketVisualTabProps {
  ticket: Ticket;
  check: VisualCheck;
}

const at = (path: string, width: number) => (row: { path: string; width: number }) => row.path === path && row.width === width;

// Every listed page at every width, so what nobody pictured shows as missing instead of as fine.
export const TicketVisualTab = ({ ticket, check }: TicketVisualTabProps) => (
  <div className="space-y-6">
    {check.pages.map((path) => (
      <section key={path} aria-label={path} className="space-y-2">
        <h2 className="font-mono text-sm break-all">{path}</h2>
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {check.widths.map((width) => (
            <VisualShotRow key={width} ticket={ticket} path={path} width={width} shot={check.shots.find(at(path, width))} baseline={check.baselines.find(at(path, width))} />
          ))}
        </ul>
      </section>
    ))}
  </div>
);
