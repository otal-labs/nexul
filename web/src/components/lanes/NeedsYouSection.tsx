import { ChevronDownIcon } from "lucide-react";
import { useState } from "react";

import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HomeRowsSkeleton } from "@/components/home/HomeRowsSkeleton";
import { LaneRow } from "@/components/lanes/LaneRow";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchLane } from "@/hooks/TicketLaneHooks";
import { LANES, laneLabel, type Lane } from "@nexul/client-core/ticketLane";
import { useInboxFilterStore } from "@/stores/inboxFilterStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const FIRST = 5;
const MORE = 20;
const MAX = 100;

// The toggle's words; Ready to merge is the one too long for a list pane's width.
const short: Record<Lane, string> = { needs_you: "Needs you", working: "Working", in_review: "In review", ready_to_merge: "To merge" };

const emptyLine: Record<Lane, string> = {
  needs_you: "Nothing needs you.",
  working: "Nothing of yours is running.",
  in_review: "Nothing of yours is in review.",
  ready_to_merge: "Nothing of yours is ready to merge.",
};

// The top of the inbox: the viewer's open tickets by lane, across the workspace, read as one request (ADR 0241).
export const NeedsYouSection = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId) ?? "";
  const lane = useInboxFilterStore((s) => s.lane);
  const setLane = useInboxFilterStore((s) => s.setLane);
  const [limit, setLimit] = useState(FIRST);
  const { data, error, isPending } = useFetchLane({ workspaceId }, lane, limit);
  const { data: projects } = useFetchProjects();
  const prefixOf = (projectId: string) => projects?.find((p) => p.id === projectId)?.prefix ?? "";
  const nothing = !!data && LANES.every((l) => data.counts[l] === 0);
  const hidden = data ? Math.min(data.total, MAX) - data.items.length : 0;
  const pick = (value: string) => {
    if (!value) return;
    setLane(value as Lane);
    setLimit(FIRST);
  };

  return (
    <section aria-label="Your lanes" className="border-b border-border pb-2">
      {isPending && (
        <div className="px-3 pt-3">
          <HomeRowsSkeleton label="Loading your lanes" />
        </div>
      )}
      {Boolean(error) && <ErrorDisplay error={error} className="p-3" />}
      {nothing && <EmptyRow className="px-3 pt-3 pb-1">Nothing needs you.</EmptyRow>}
      {data && !nothing && (
        <>
          <div className="overflow-x-auto px-2 pt-3 pb-1.5">
            <ToggleGroup type="single" variant="segmented" size="xs" value={lane} onValueChange={pick} aria-label="Lane">
              {LANES.map((l) => (
                <ToggleGroupItem key={l} value={l} aria-label={`${laneLabel[l]}, ${data.counts[l]}`} title={laneLabel[l]} className="gap-0.5 px-1.5">
                  {short[l]}
                  {/* An empty lane's zero is left out, so the four fit a list pane's width. */}
                  {data.counts[l] > 0 && <span className="font-mono text-micro tabular-nums text-muted-foreground">{data.counts[l]}</span>}
                </ToggleGroupItem>
              ))}
            </ToggleGroup>
          </div>
          {data.items.length === 0 && <EmptyRow className="px-3 py-2">{emptyLine[lane]}</EmptyRow>}
          {data.items.length > 0 && (
            <EnterList arrival="rise" aria-label={laneLabel[lane]}>
              {data.items.map((item) => (
                <LaneRow key={item.ticket.id} item={item} prefix={prefixOf(item.ticket.project_id)} />
              ))}
            </EnterList>
          )}
          {hidden > 0 && (
            <button
              type="button"
              onClick={() => setLimit((n) => Math.min(n + MORE, MAX))}
              className="ml-3 inline-flex items-center gap-1.5 rounded-md py-1 text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:text-foreground inset-focus pointer-coarse:py-2.5"
            >
              <span className="font-mono tabular-nums">{hidden}</span> more
              <ChevronDownIcon className="size-3" aria-hidden />
            </button>
          )}
        </>
      )}
    </section>
  );
};
