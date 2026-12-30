import { useRouter, type Href } from "expo-router";
import { useCallback } from "react";

import { NotificationKind, SubjectType } from "@nexul/client-core/notifications";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { LanesSection } from "@/components/inbox/LanesSection";
import { NotificationFeed } from "@/components/inbox/NotificationFeed";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { CheckCheck, Inbox, Search } from "@/components/ui/glyphs";
import { useFetchNotifications, useMarkAllNotificationsRead, useMarkNotificationRead, useMarkNotificationUnread } from "@/hooks/NotificationHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { useReadAhead } from "@/lib/readAhead";
import { noticesAbout, type Notification } from "@/models/Notification";
import { WAITING_RUN } from "@/models/Play";

// A notice about a doc's questions opens the doc on them.
const isQuestionsNotice = (notification: Notification) =>
  notification.kind === NotificationKind.DocQuestionsAsked || notification.kind === NotificationKind.DocQuestionsAnswered;

// The subjects that open under the Board tab, which a viewer without tickets:read doesn't have.
export const BOARD_SUBJECTS: ReadonlySet<string> = new Set([SubjectType.Ticket, SubjectType.SecretFindings, SubjectType.MailAddress, SubjectType.DocsMirror]);

// Exported so a tapped push notification can land on the same screen, without duplicating the mapping.
// A ticket opens on the Board tab, which a viewer without tickets:read doesn't have.
export const subjectRoute = (notification: Notification, canReadTickets: boolean): Href | null => {
  if (notification.subject_type === SubjectType.Ticket) return canReadTickets ? `/board/ticket/${notification.subject_id}` : null;
  if (notification.subject_type === SubjectType.Doc && isQuestionsNotice(notification)) return `/more/docs/${notification.subject_id}?view=questions`;
  // A requested change opens on the doc's Changes, where it waits for review; a decided one has left them.
  if (notification.subject_type === SubjectType.Doc && notification.kind === NotificationKind.DocChangeProposed) return `/more/docs/${notification.subject_id}?view=changes`;
  if (notification.subject_type === SubjectType.Doc) return `/more/docs/${notification.subject_id}`;
  // Only people who read the stack are told of it, and a screen they can't open renders the plain not-found state.
  if (notification.subject_type === SubjectType.Stack) return `/deploys/stack/${notification.subject_id}`;
  // A meeting shows only to the people in it, so there is no area to gate on.
  if (notification.subject_type === SubjectType.Meeting) return `/more/calendar/${notification.subject_id}`;
  // Only the machine's managers are told, and one who no longer sees it gets the plain not-found state.
  if (notification.subject_type === SubjectType.Machine) return `/more/runners/machine/${notification.subject_id}`;
  // Only people who may write the project's memories are told, so the screen opens for whoever gets the notice.
  if (notification.subject_type === SubjectType.MemoryProposals) return `/inbox/proposals/${notification.subject_id}`;
  // Only people who may read the project's stacks are told, which is all the screen needs; a week's id is "<project>:<its Monday>".
  if (notification.subject_type === SubjectType.OnCall || notification.subject_type === SubjectType.OnCallWeek)
    return `/inbox/on-call/${notification.subject_id.split(":")[0] ?? ""}`;
  // Only the member asked is told, and they may post in the conversation.
  if (notification.subject_type === SubjectType.Conversation) return `/chat/${notification.subject_id}`;
  // Only the token's owner is told, and a phone session is theirs to decide on.
  if (notification.subject_type === SubjectType.Approval) return `/inbox/approvals/${notification.subject_id}`;
  // The notice's own text says how close the month is; the screen reads it by the notice's id.
  if (notification.subject_type === SubjectType.RunCaps) return `/inbox/run-caps/${notification.id}`;
  // Only the destination's owner is told; it opens where its last sends say why and its switch turns it back on.
  if (notification.subject_type === SubjectType.Destination) return { pathname: "/more/destinations/[id]", params: { id: notification.subject_id, workspace: notification.workspace_id } };
  // Only people who may read the instance's settings are told; the screen reads the notice's title by its id.
  if (notification.subject_type === SubjectType.Backups) return { pathname: "/more/backups", params: { notice: notification.id } };
  // The digest reads its project and week from the notice itself, so a link names only the notice.
  if (notification.subject_type === SubjectType.Shipped) return `/inbox/shipped/${notification.id}`;
  if (notification.subject_type === SubjectType.Memory) return `/more/memories/${notification.subject_id}`;
  if (notification.subject_type === SubjectType.Automation) return `/more/automations/${notification.subject_id}`;
  if (notification.subject_type === SubjectType.AccessReview) return "/more/access-review";
  // Only the project's managers who may see findings are told; the repositories open under the Board, which needs tickets:read.
  if (notification.subject_type === SubjectType.SecretFindings)
    return canReadTickets ? { pathname: "/board/repos/[projectId]", params: { projectId: notification.subject_id, notice: notification.id } } : null;
  // Dropped mail and a failing docs mirror show in the project's settings, which open under the Board too.
  if (notification.subject_type === SubjectType.MailAddress || notification.subject_type === SubjectType.DocsMirror)
    return canReadTickets ? { pathname: "/board/project/[id]", params: { id: notification.subject_id } } : null;
  // Computers, Interviews, sweeps and secrets manager tokens have no phone screen; their notices only mark read.
  return null;
};

// Known without a read, so a tapped push and a tapped row both move at once: a question opens on its run's screen, which finds the run.
export const noticeRoute = (notification: Notification, ticketsReadable: boolean): Href | null => {
  if (notification.kind !== NotificationKind.PlayRunWaiting) return subjectRoute(notification, ticketsReadable);
  const params = { id: WAITING_RUN, type: notification.subject_type, target: notification.subject_id };
  if (notification.subject_type === SubjectType.Ticket && ticketsReadable) return { pathname: "/board/run/[id]", params };
  return { pathname: "/more/runs/[id]", params };
};

// The ticket a notice opens, whose text is asked for before the screen asks for everything around it.
export const noticeTicket = (notification: Notification): string | undefined =>
  notification.subject_type === SubjectType.Ticket && notification.kind !== NotificationKind.PlayRunWaiting ? notification.subject_id : undefined;

const emptyMessage = "Assignments, mentions and play runs waiting on you land here.";

export const InboxScreen = () => {
  const router = useRouter();
  const readAhead = useReadAhead();
  const { data, error, isPending, isRefetching, refetch } = useFetchNotifications();
  const { mutate: markRead } = useMarkNotificationRead();
  const { mutate: markUnread } = useMarkNotificationUnread();
  const markAllRead = useMarkAllNotificationsRead();
  const canReadTickets = useAreaAccess()?.("tickets") ?? false;
  const waited = useLoaderShown(isPending);
  const unread = data?.some((n) => !n.read) ?? false;

  // A row stands for every notice about its subject, so reading it reads them all.
  const readAll = useCallback(
    (notification: Notification) => {
      for (const notice of noticesAbout(data ?? [], notification)) if (!notice.read) markRead(notice.id);
    },
    [data, markRead],
  );
  const onSelect = useCallback(
    (notification: Notification) => {
      const target = noticeRoute(notification, canReadTickets);
      const ticket = noticeTicket(notification);
      if (target && ticket) readAhead(ticketQuery.options(ticket, ""));
      if (target) router.push(target, { withAnchor: true });
      readAll(notification);
    },
    [readAll, canReadTickets, router, readAhead],
  );

  return (
    <Screen
      root
      title="Inbox"
      actions={
        <>
          <CapsuleButton icon={Search} label="Search" onPress={() => router.push("/more/search")} />
          <CapsuleButton icon={CheckCheck} label="Mark all read" disabled={!unread || markAllRead.isPending} onPress={() => markAllRead.mutate()} />
        </>
      }
    >
      {!data && (
        <ScreenFill>
          {canReadTickets && <LanesSection />}
          {isPending && <Skeleton message="Loading the inbox" mark={38} sub />}
          {error && <ErrorDisplay error={error} />}
        </ScreenFill>
      )}
      {data && data.length === 0 && !canReadTickets && (
        <ScreenFill>
          <EmptyState icon={Inbox} title="Nothing needs you" message={emptyMessage} />
        </ScreenFill>
      )}
      {data && (data.length > 0 || canReadTickets) && (
        <HandOff after={waited}>
          <NotificationFeed
            notifications={data}
            lanes={canReadTickets}
            empty={<EmptyState size="compact" icon={Inbox} title="No notifications" message={emptyMessage} />}
            refreshing={isRefetching}
            onRefresh={() => void refetch()}
            onSelect={onSelect}
            onMarkRead={readAll}
            onMarkUnread={(notification) => markUnread(notification.id)}
          />
        </HandOff>
      )}
    </Screen>
  );
};
