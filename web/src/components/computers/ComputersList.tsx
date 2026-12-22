import { ActivityIcon } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ComputerListRow } from "@/components/computers/ComputerListRow";
import { DrillChevron } from "@/components/computers/DrillChevron";
import { SortableComputerOrder } from "@/components/computers/DefaultsOrderList";
import { RunSettingsGroup } from "@/components/computers/RunSettingsGroup";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ListPaneGroup } from "@/components/listpane/ListPaneGroup";
import { ListPaneRow } from "@/components/listpane/ListPaneRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { OpenComputerCodes } from "@/components/settings/OpenComputerCodes";
import { useListSharedComputers } from "@/hooks/ComputerHooks";
import { useFetchLiveSessions } from "@/hooks/LiveSessionHooks";
import { useListOrderComputers, useClearUnfinishedComputers, useListComputers } from "@/hooks/PairingHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { computersSearch, SESSIONS_ID } from "@/models/Agent";
import { sharedOutOfOrder, unfinishedComputers } from "@/models/SharedComputer";
import { formatRelativeTime } from "@/utils/TimeUtility";

// Add a computer saved a blank row before its install ran; the ones that never enrolled sit here until cleared.
const UnfinishedSetupsRow = () => {
  const { data: computers } = useListComputers();
  const clear = useClearUnfinishedComputers();
  const { open: confirm } = useConfirmationDialog();
  const unfinished = unfinishedComputers(computers ?? []);
  if (unfinished.length === 0) return null;

  const count = unfinished.length;
  const newest = unfinished.map((c) => c.created_at).sort().at(-1);
  const clearAll = async () => {
    const ok = await confirm({
      title: count === 1 ? "Remove this setup?" : `Remove these ${count} setups?`,
      message: "Each was started and never finished installing, so nothing is paired. Add a computer starts a new one.",
      confirmLabel: "Remove",
    });
    if (ok) clear.mutate(unfinished);
  };

  return (
    <div className="mx-3 mt-3 flex items-center justify-between gap-3 border-t border-border pt-3 text-xs text-muted-foreground">
      <p className="min-w-0">
        {count === 1 ? "1 unfinished setup" : `${count} unfinished setups`}
        {newest && ` · started ${formatRelativeTime(newest)}`}
      </p>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-7 shrink-0 px-2 text-xs text-destructive hover:bg-destructive/10 hover:text-destructive"
        title="Removes the half-added computers; nothing ran on them"
        loading={clear.isPending}
        onClick={() => void clearAll()}
      >
        {count === 1 ? "Remove setup" : `Remove ${count} setups`}
      </Button>
    </div>
  );
};

interface LiveSessionsRowProps {
  selected: boolean;
}

const LiveSessionsRow = ({ selected }: LiveSessionsRowProps) => {
  const { data } = useFetchLiveSessions();
  const sessions = data?.computers.flatMap((c) => c.sessions) ?? [];
  const team = data?.team?.length ?? 0;
  const waiting = sessions.filter((s) => s.state === "waiting").length;

  return (
    <ListPaneGroup plain label="Going on now" count={sessions.length + team}>
      <ListPaneRow
        to={computersSearch(SESSIONS_ID)}
        title="Live sessions"
        leading={<ActivityIcon aria-hidden className="size-3.5 text-muted-foreground" />}
        snippet={[waiting > 0 && `${waiting} waiting for you`, team > 0 && `${team} from your team`].filter(Boolean).join(" · ")}
        trailing={<DrillChevron />}
        selected={selected}
      />
    </ListPaneGroup>
  );
};

interface ComputersListProps {
  current: string;
}

// Your computers in run order (ADR 0165) with those shared with you beside them, then where runs go.
export const ComputersList = ({ current }: ComputersListProps) => {
  const { data: computers, isPending, error } = useListOrderComputers();
  const { data: sharedAll } = useListSharedComputers();
  const shared = sharedOutOfOrder(sharedAll ?? []);

  return (
    <div className="pb-8">
      {isPending && <LoadingDisplay label="Loading computers…" />}
      {error && <ErrorDisplay error={error} title="Couldn't load your computers." />}
      {computers && computers.length > 0 && (
        <SortableComputerOrder>
          <ListPaneGroup plain label="Your computers" caption="Your computers · run order" count={computers.length}>
            {computers.map((computer, i) => (
              <ComputerListRow key={computer.id} computer={computer} rank={i + 1} sortable={computers.length > 1} selected={computer.id === current} />
            ))}
          </ListPaneGroup>
        </SortableComputerOrder>
      )}
      {computers && computers.length === 0 && (
        <ListPaneGroup plain label="Your computers" count={0}>
          <li>
            <EmptyRow className="px-3 py-2 text-xs">No computers yet</EmptyRow>
          </li>
        </ListPaneGroup>
      )}
      {shared.length > 0 && (
        <ListPaneGroup plain label="Shared with you" count={shared.length}>
          {shared.map((computer) => (
            <ComputerListRow key={computer.id} computer={computer} sortable={false} selected={computer.id === current} />
          ))}
        </ListPaneGroup>
      )}
      <UnfinishedSetupsRow />
      {computers && <LiveSessionsRow selected={current === SESSIONS_ID} />}
      <div className="px-3 empty:hidden">
        <OpenComputerCodes />
      </div>
      <RunSettingsGroup current={current} />
    </div>
  );
};
