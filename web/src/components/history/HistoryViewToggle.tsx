import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { HistoryView } from "@/models/History";

interface HistoryViewToggleProps {
  view: HistoryView;
  onView: (view: HistoryView) => void;
  /** Code can be a push nobody merged yet, so its unmarked side is the whole file, not a previous version. */
  code?: boolean;
}

// The picked version with its changes marked, or as it read.
export const HistoryViewToggle = ({ view, onView, code = false }: HistoryViewToggleProps) => (
  <ToggleGroup
    type="single"
    variant="segmented"
    size="xs"
    aria-label="Version view"
    value={view}
    // Radix reports "" when the chosen side is pressed again; the view stands.
    onValueChange={(next) => next && onView(next as HistoryView)}
    className="shrink-0"
  >
    <ToggleGroupItem value="changes">What changed</ToggleGroupItem>
    <ToggleGroupItem value="as-it-was">{code ? "Whole file" : "Previous version"}</ToggleGroupItem>
  </ToggleGroup>
);
