import { useState } from "react";

import { MessageImage } from "@/components/chat/MessageImage";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { VisualDifferences } from "@/components/visual/VisualDifferences";
import { BaselineSource } from "@/components/visual/BaselineSource";
import type { VisualBaseline, VisualShot } from "@/models/VisualCheck";

interface VisualComparisonProps {
  shot: VisualShot;
  baseline: VisualBaseline;
  ticketId: string;
}

export const VisualComparison = ({ shot, baseline, ticketId }: VisualComparisonProps) => {
  const [view, setView] = useState("sides");
  const name = `${shot.path} at ${shot.width} px`;
  return (
    <div className="space-y-3">
      <ToggleGroup type="single" variant="segmented" size="xs" aria-label={`How to compare ${name}`} value={view} onValueChange={(next) => next && setView(next)}>
        <ToggleGroupItem value="sides">Side by side</ToggleGroupItem>
        <ToggleGroupItem value="marks">Differences</ToggleGroupItem>
      </ToggleGroup>
      {view === "sides" && (
        <div className="grid grid-cols-2 items-start gap-3">
          <figure className="min-w-0 space-y-1.5">
            <figcaption className="text-xs text-muted-foreground">Before, <BaselineSource baseline={baseline} ticketId={ticketId} /></figcaption>
            <MessageImage src={baseline.picture.src} alt={`${name}, before`} />
          </figure>
          <figure className="min-w-0 space-y-1.5">
            <figcaption className="text-xs text-muted-foreground">After</figcaption>
            <MessageImage src={shot.picture.src} alt={`${name}, after`} />
          </figure>
        </div>
      )}
      {view === "marks" && <VisualDifferences before={baseline.picture} after={shot.picture} name={name} />}
    </div>
  );
};
