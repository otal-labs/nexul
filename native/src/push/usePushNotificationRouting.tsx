import { useRouter, type Href, type ImperativeRouter } from "expo-router";
import * as Notifications from "expo-notifications";
import { useEffect } from "react";

import { AREA_PERMISSION, projectPermissions } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { subjectRoute } from "@/components/inbox/InboxScreen";
import { meQuery } from "@/hooks/AuthHooks";
import { getNotificationsKey } from "@/hooks/NotificationHooks";
import { targetRunsQuery } from "@/hooks/TrailHooks";
import { myRoleQuery } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import { NotificationKind, SubjectType, type Notification } from "@/models/Notification";
import { runRoute, type PlayType } from "@/models/Play";

// The Inbox caches one list per workspace and a push can come from any of them; the unscoped list holds them all.
const findNotification = async (notificationId: string): Promise<Notification | undefined> => {
  const cached = queryClient
    .getQueriesData<Notification[]>({ queryKey: [getNotificationsKey] })
    .flatMap(([, list]) => list ?? [])
    .find((n) => n.id === notificationId);
  if (cached) return cached;
  const notifications = await api.get<Notification[]>("/api/notifications");
  return notifications.find((n) => n.id === notificationId);
};

// The same answer the Inbox's useAreaAccess gives, for the workspace the notification belongs to.
const canReadTickets = async (workspaceId: string): Promise<boolean> => {
  const role = await queryClient.ensureQueryData(myRoleQuery.options(workspaceId));
  return projectPermissions(role, undefined).includes(AREA_PERMISSION.tickets);
};

// The notice names the run's target, not the run: the newest run there still waiting on an answer, the viewer's own first.
// No retries: a tap falls back to the target at once rather than wait on a failing lookup.
const waitingRunId = async (notification: Notification): Promise<string | undefined> => {
  const runs = await queryClient.fetchQuery({ ...targetRunsQuery.options(notification.subject_type as PlayType, notification.subject_id), retry: false });
  const me = await queryClient.ensureQueryData(meQuery.options());
  const waiting = runs.filter((run) => run.state === "waiting" && run.question && !run.question.answer);
  return (waiting.find((run) => run.starter_id === me.user.id) ?? waiting[0])?.id;
};

// A run whose question was answered, or that can't be read, leaves the push on its target as before.
const waitingRunRoute = async (notification: Notification, ticketsReadable: boolean): Promise<Href | null> => {
  if (notification.kind !== NotificationKind.PlayRunWaiting) return null;
  const runId = await waitingRunId(notification).catch(() => undefined);
  if (!runId) return null;
  return runRoute(notification.subject_type === SubjectType.Ticket && ticketsReadable ? "board" : "more", runId) as Href;
};

// Tapping only navigates; the mark-read call stays where the Inbox already makes it.
const openNotification = async (notificationId: string, router: ImperativeRouter): Promise<void> => {
  router.push("/inbox" as Href);
  const notification = await findNotification(notificationId);
  if (!notification) return;
  // Only a ticket's route depends on the viewer's role; anything else opens without reading it.
  const ticketsReadable = notification.subject_type === SubjectType.Ticket && (await canReadTickets(notification.workspace_id));
  const target = (await waitingRunRoute(notification, ticketsReadable)) ?? subjectRoute(notification, ticketsReadable);
  if (target) router.push(target, { withAnchor: true });
};

const notificationIdFrom = (response: Notifications.NotificationResponse): string | undefined => {
  const id = response.notification.request.content.data?.notification_id;
  return typeof id === "string" ? id : undefined;
};

// Handles both a cold start (app opened by the tap) and a warm tap while the app is already running.
export const usePushNotificationRouting = (): void => {
  const router = useRouter();

  useEffect(() => {
    const handle = (response: Notifications.NotificationResponse) => {
      const notificationId = notificationIdFrom(response);
      if (notificationId) void openNotification(notificationId, router);
    };

    const initial = Notifications.getLastNotificationResponse();
    if (initial) {
      handle(initial);
      Notifications.clearLastNotificationResponse();
    }

    const subscription = Notifications.addNotificationResponseReceivedListener(handle);
    return () => subscription.remove();
  }, [router]);
};
