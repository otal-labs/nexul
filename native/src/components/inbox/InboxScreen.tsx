import { useRouter, type Href } from "expo-router";
import Inbox from "lucide-react-native/icons/inbox";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HandOff, useLoaderShown } from "@/components/HandOff";
import { InboxHeader } from "@/components/inbox/InboxHeader";
import { NotificationFeed } from "@/components/inbox/NotificationFeed";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { FieldScreen } from "@/components/FieldScreen";
import { meQuery } from "@/hooks/AuthHooks";
import { useFetchNotifications, useMarkNotificationRead, useMarkNotificationUnread } from "@/hooks/NotificationHooks";
import { targetRunsQuery } from "@/hooks/TrailHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import { NotificationKind, SubjectType, type Notification } from "@/models/Notification";
import { runRoute, type PlayType } from "@/models/Play";

// A notice about a doc's questions opens the doc on them.
const isQuestionsNotice = (notification: Notification) =>
  notification.kind === NotificationKind.DocQuestionsAsked || notification.kind === NotificationKind.DocQuestionsAnswered;

// A memory has no phone screen yet (ticket 11's scope); its notifications mark read with nothing to open.
// Exported so a tapped push notification can land on the same screen, without duplicating the mapping.
// A ticket opens on the Board tab, which a viewer without tickets:read doesn't have.
export const subjectRoute = (notification: Notification, canReadTickets: boolean): Href | null => {
  if (notification.subject_type === SubjectType.Ticket) return canReadTickets ? `/board/ticket/${notification.subject_id}` : null;
  if (notification.subject_type === SubjectType.Doc && isQuestionsNotice(notification)) return `/more/docs/${notification.subject_id}?view=questions`;
  if (notification.subject_type === SubjectType.Doc) return `/more/docs/${notification.subject_id}`;
  // Only people who read the stack are told of it, and a screen they can't open renders the plain not-found state.
  if (notification.subject_type === SubjectType.Stack) return `/deploys/stack/${notification.subject_id}`;
  // A meeting shows only to the people in it, so there is no area to gate on.
  if (notification.subject_type === SubjectType.Meeting) return `/more/calendar/${notification.subject_id}`;
  return null;
};

// The notice names the run's target, not the run, and goes to the run's starter alone: the viewer's newest run there
// still waiting on an answer. Offline or failing, the lookup gives up at once (no wait for the network, no retries).
const waitingRunId = async (notification: Notification): Promise<string | undefined> => {
  const options = { retry: false, networkMode: "always" } as const;
  const runs = await queryClient.fetchQuery({ ...targetRunsQuery.options(notification.subject_type as PlayType, notification.subject_id), ...options });
  const me = await queryClient.ensureQueryData({ ...meQuery.options(), ...options });
  return runs.find((run) => run.starter_id === me.user.id && run.state === "waiting" && run.question && !run.question.answer)?.id;
};

// A run whose question was answered, or that can't be read, leaves the tap on its target as before; the push and the row agree.
export const waitingRunRoute = async (notification: Notification, ticketsReadable: boolean): Promise<Href | null> => {
  if (notification.kind !== NotificationKind.PlayRunWaiting) return null;
  const runId = await waitingRunId(notification).catch(() => undefined);
  if (!runId) return null;
  return runRoute(notification.subject_type === SubjectType.Ticket && ticketsReadable ? "board" : "more", runId) as Href;
};

export const InboxScreen = () => {
  const router = useRouter();
  const { data, error, isPending, isRefetching, refetch } = useFetchNotifications();
  const markRead = useMarkNotificationRead();
  const markUnread = useMarkNotificationUnread();
  const canReadTickets = useAreaAccess()?.("tickets") ?? false;
  const waited = useLoaderShown(isPending);

  const onSelect = async (notification: Notification) => {
    if (!notification.read) markRead.mutate(notification.id);
    const target = (await waitingRunRoute(notification, canReadTickets)) ?? subjectRoute(notification, canReadTickets);
    if (target) router.push(target, { withAnchor: true });
  };

  return (
    <FieldScreen>
      {!(data && data.length > 0) && <InboxHeader notifications={data} />}
      {isPending && <LoadingDisplay message="Loading the inbox" />}
      {error && <ErrorDisplay error={error} />}
      {data && data.length === 0 && (
        <EmptyState icon={Inbox} title="Nothing needs you" message="Assignments, mentions and play runs waiting on you land here." />
      )}
      {data && data.length > 0 && (
        <HandOff after={waited}>
          <NotificationFeed
            notifications={data}
            refreshing={isRefetching}
            onRefresh={() => void refetch()}
            onSelect={(notification) => void onSelect(notification)}
            onMarkRead={(notification) => markRead.mutate(notification.id)}
            onMarkUnread={(notification) => markUnread.mutate(notification.id)}
          />
        </HandOff>
      )}
    </FieldScreen>
  );
};
