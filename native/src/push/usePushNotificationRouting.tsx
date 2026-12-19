import { useRouter, type Href, type ImperativeRouter } from "expo-router";
import * as Notifications from "expo-notifications";
import { useEffect } from "react";

import { AREA_PERMISSION, projectPermissions } from "@nexul/client-core/permissions";

import { subjectRoute, waitingRunRoute } from "@/components/inbox/InboxScreen";
import { findNotification } from "@/hooks/NotificationHooks";
import { myRoleQuery } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import { SubjectType } from "@/models/Notification";
import { answerFromAction } from "@/push/questionPush";

// The same answer the Inbox's useAreaAccess gives, for the workspace the notification belongs to.
const canReadTickets = async (workspaceId: string): Promise<boolean> => {
  const role = await queryClient.ensureQueryData(myRoleQuery.options(workspaceId));
  return projectPermissions(role, undefined).includes(AREA_PERMISSION.tickets);
};

// Tapping only navigates; the mark-read call stays where the Inbox already makes it.
const openNotification = async (notificationId: string, router: ImperativeRouter): Promise<void> => {
  router.push("/inbox" as Href);
  const notification = await findNotification(queryClient, notificationId);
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
      // A question's button pressed while the app is open answers in place; the task handles it while the app is away.
      if (response.actionIdentifier !== Notifications.DEFAULT_ACTION_IDENTIFIER) return void answerFromAction(response);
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
