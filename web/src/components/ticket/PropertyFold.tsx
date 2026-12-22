import { ChevronDownIcon } from "lucide-react";
import { Fragment, useId, useState, type ReactNode } from "react";

import { liveRowClass, rowClass, rowIconClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useFetchMe } from "@/hooks/AuthHooks";
import { cn } from "@/lib/utils";
import { useEmptyPropertiesStore } from "@/stores/emptyPropertiesStore";
import { countLabel } from "@/utils/CountUtility";

export interface PropertyRow {
  key: string;
  empty: boolean;
  row: ReactNode;
}

interface PropertyFoldProps {
  rows: PropertyRow[];
  /** Some rows are still on their way, so the count waits for them instead of climbing. */
  loading: boolean;
}

// The rows with a value, then the ones without behind one row that opens them right after it, so Tab goes on into them.
// A row that had a value while the ticket was open keeps its place: what someone just emptied never hides under their hand.
export const PropertyFold = ({ rows, loading }: PropertyFoldProps) => {
  const { data: me } = useFetchMe();
  const userId = me?.user?.id ?? "";
  const open = useEmptyPropertiesStore((s) => s.open[userId] ?? false);
  const setOpen = useEmptyPropertiesStore((s) => s.setOpen);
  const [places, setPlaces] = useState<Record<string, "above" | "below">>({});
  const id = useId();
  const below = rows.filter((r) => places[r.key] === "below");
  // One row behind a row of the same height saves nothing.
  const folds = below.length > 1 && below.some((r) => r.empty);
  const folded = folds && !open;

  // A row is placed as it first loads. One filled in later moves up only from behind the closed fold: moving it where it
  // shows would drop the focus on it.
  const placing = rows.filter((r) => !places[r.key] || (folded && places[r.key] === "below" && !r.empty));
  if (placing.length > 0) setPlaces({ ...places, ...Object.fromEntries(placing.map((r) => [r.key, r.empty ? "below" : "above"])) });

  return (
    <>
      {rows.filter((r) => places[r.key] === "above").map((r) => (
        <Fragment key={r.key}>{r.row}</Fragment>
      ))}
      {folds && !loading && (
        <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(userId, !open)} className={cn(rowClass, liveRowClass, "hit-area text-xs text-muted-foreground")}>
          <span className={rowIconClass}>
            <ChevronDownIcon className={cn("size-3.5 transition-transform duration-150 ease-standard", open && "rotate-180")} aria-hidden />
          </span>
          {countLabel(below.filter((r) => r.empty).length, "empty property", "empty properties")}
        </button>
      )}
      <div id={id} hidden={folded} className="flex flex-col">
        {!folded && below.map((r) => <Fragment key={r.key}>{r.row}</Fragment>)}
      </div>
    </>
  );
};
