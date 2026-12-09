import { InboxIcon } from "lucide-react";
import { useParams } from "react-router";

import { ListDetailLayout } from "@/components/listpane/ListDetailLayout";
import { ListDetailPlaceholder } from "@/components/listpane/ListDetailPlaceholder";
import { NotificationDetailPanel } from "@/components/notifications/NotificationDetailPanel";
import { NotificationsSidebar } from "@/components/notifications/NotificationsSidebar";
import { useFetchInbox, useMarkAllNotificationsRead, useSelectedInboxRow } from "@/hooks/NotificationHooks";
import { EmbeddedCrumbsContext } from "@/hooks/useEmbeddedCrumbs";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { TicketPage } from "@/pageChunks";

// The open row is the path's; a row that is no longer listed falls back to the placeholder beside the list.
export const InboxPage = () => {
  const { rowKey } = useParams();
  const { data, error, isPending } = useFetchInbox();
  const selected = useSelectedInboxRow();
  const markAllRead = useMarkAllNotificationsRead();
  const wsPath = useWorkspacePath();
  // A deep link opens a row at once, so its ticket chunk loads alongside the inbox's read instead of after it.
  if (rowKey && !TicketPage.isLoaded()) void TicketPage.preload();

  return (
    <EmbeddedCrumbsContext value={[{ label: "Inbox", to: wsPath("/inbox") }]}>
      <ListDetailLayout
        hasSelection={!!rowKey && (isPending || !!selected)}
        list={
          <NotificationsSidebar
            entries={data}
            error={error}
            isLoading={isPending}
            onMarkAllRead={() => markAllRead.mutate()}
            isMarkingAllRead={markAllRead.isPending}
          />
        }
        placeholder={!!data?.length && <ListDetailPlaceholder icon={InboxIcon} title="Select a notification" />}
        detail={<NotificationDetailPanel selected={selected?.notification} />}
      />
    </EmbeddedCrumbsContext>
  );
};
