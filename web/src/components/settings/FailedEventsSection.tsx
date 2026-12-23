import { InboxIcon } from "lucide-react";
import { useState } from "react";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { FailedEventRow } from "@/components/settings/FailedEventRow";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { Button } from "@/components/ui/button";
import { useIsInstanceOwner } from "@/hooks/AccessHooks";
import { useDeleteFailedEvents, useFetchFailedEvents } from "@/hooks/FailedEventHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";

const failedEvents = (n: number) => (n === 1 ? "1 failed event" : `${n} failed events`);

// Reading and replaying go with the instance's settings; deleting is the Owner's alone.
export const FailedEventsSection = () => {
  const { data, isPending, error, hasNextPage, isFetchingNextPage, fetchNextPage } = useFetchFailedEvents();
  const owner = useIsInstanceOwner();
  const remove = useDeleteFailedEvents();
  const { open: confirm } = useConfirmationDialog();
  const [ticked, setTicked] = useState<string[]>([]);
  const events = data?.pages.flatMap((p) => p.items) ?? [];
  const total = data?.pages[0]?.total ?? 0;
  const newest = events[0];
  // One replayed or deleted elsewhere leaves the list, and the pick with it.
  const picked = ticked.filter((id) => events.some((e) => e.id === id));

  const onDelete = async (count: number, which: { ids: string[] } | { through: string }) => {
    const ok = await confirm({
      title: `Delete ${failedEvents(count)}?`,
      message: "What they should have set off never happens, and they can't be replayed. This can't be undone.",
      confirmLabel: "Delete",
      destructive: true,
    });
    if (ok) remove.mutate(which, { onSuccess: () => setTicked([]) });
  };

  return (
    <SettingsCard
      id="failed-events"
      title="Failed events"
      description="Events whose work was given up after several tries. Replay one once its cause is fixed: only what didn't handle it runs."
      icon={InboxIcon}
      footer={
        owner &&
        newest && (
          <>
            {picked.length > 0 && (
              <Button type="button" variant="outline" size="sm" disabled={remove.isPending} onClick={() => void onDelete(picked.length, { ids: picked })}>
                Delete {picked.length} picked
              </Button>
            )}
            <Button type="button" variant="outline" size="sm" disabled={remove.isPending} onClick={() => void onDelete(total, { through: newest.id })}>
              Delete all {total}
            </Button>
          </>
        )
      }
    >
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && events.length === 0 && <EmptyRow flush>No failed events.</EmptyRow>}
      {events.length > 0 && (
        <ul className={settingsListClass}>
          {events.map((event) => (
            <FailedEventRow
              key={event.id}
              event={event}
              picked={picked.includes(event.id)}
              onPick={owner ? (on) => setTicked(on ? [...picked, event.id] : picked.filter((id) => id !== event.id)) : undefined}
            />
          ))}
        </ul>
      )}
      {hasNextPage && (
        <Button type="button" variant="ghost" size="sm" loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          Show more
        </Button>
      )}
    </SettingsCard>
  );
};
