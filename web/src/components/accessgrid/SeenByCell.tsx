import { OverflowCount } from "@/components/OverflowCount";
import { nameText } from "@/components/accessgrid/gridStyles";
import { cn } from "@/lib/utils";

interface SeenByCellProps {
  hiddenFrom: string[];
}

// Out of flow like a row's name, so a long list truncates inside the column instead of widening the grid.
const line = cn(nameText, "text-left font-sans text-sm text-foreground");

// Who sees a public channel, in words: everyone, or everyone but the roles it is hidden from, which a tap or click lists.
export const SeenByCell = ({ hiddenFrom }: SeenByCellProps) => {
  if (hiddenFrom.length === 0) {
    return <span className="block text-sm text-muted-foreground">Everyone</span>;
  }
  return (
    <span className="relative block h-5">
      <OverflowCount label="Hidden from" items={hiddenFrom} className={line}>
        Everyone but {hiddenFrom.join(", ")}
      </OverflowCount>
    </span>
  );
};
