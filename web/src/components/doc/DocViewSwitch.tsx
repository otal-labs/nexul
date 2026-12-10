import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { DocView } from "@/hooks/useDocView";

interface DocViewSwitchProps {
  view: DocView;
  ticketCount: number;
  questions: boolean;
  waiting: number;
  changes: number;
  onChange: (view: DocView) => void;
}

const countClass = "font-mono text-xs text-muted-foreground tabular-nums";

// The doc page's "Doc | Tickets N | Questions N | Changes N" switch; Changes counts the change requests waiting on review.
export const DocViewSwitch = ({ view, ticketCount, questions, waiting, changes, onChange }: DocViewSwitchProps) => (
  <ToggleGroup
    type="single"
    variant="segmented"
    size="xs"
    value={view}
    // Radix reports "" when the active item is clicked again; keep the current view.
    onValueChange={(value) => value && onChange(value as DocView)}
    aria-label="Doc views"
  >
    <ToggleGroupItem value="doc" className="h-6">Doc</ToggleGroupItem>
    {ticketCount > 0 && (
      <ToggleGroupItem value="tickets" className="h-6 gap-1.5" aria-label={`Tickets, ${ticketCount}`}>
        Tickets
        <span className={countClass}>{ticketCount}</span>
      </ToggleGroupItem>
    )}
    {questions && (
      <ToggleGroupItem value="questions" className="h-6 gap-1.5" aria-label={waiting > 0 ? `Questions, ${waiting} waiting` : "Questions"}>
        Questions
        {waiting > 0 && <span className={countClass}>{waiting}</span>}
      </ToggleGroupItem>
    )}
    {changes > 0 && (
      <ToggleGroupItem value="changes" className="h-6 gap-1.5" aria-label={`Changes, ${changes} waiting`}>
        Changes
        <span className={countClass}>{changes}</span>
      </ToggleGroupItem>
    )}
  </ToggleGroup>
);
