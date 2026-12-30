import { isCancelledError } from "@tanstack/react-query";
import { useNavigationContainerRef, useRouter, type Href, type ImperativeRouter } from "expo-router";
import * as Notifications from "expo-notifications";
import { useEffect } from "react";

import { AREA_PERMISSION, projectPermissions } from "@nexul/client-core/permissions";

import { BOARD_SUBJECTS, noticeRoute, noticeTicket } from "@/components/inbox/InboxScreen";
import { findNotification } from "@/hooks/NotificationHooks";
import { ticketQuery } from "@/hooks/TicketHooks";
import { myRoleQuery, workspacesQuery } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import type { Workspace } from "@/models/Workspace";
import { answerFromAction } from "@/push/questionPush";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The same answer the Inbox's useAreaAccess gives, for the workspace the notification belongs to.
const canReadTickets = async (workspaceId: string): Promise<boolean> => {
  // Fetches only a role that is missing or kept from an earlier launch, which may be from before this project was theirs.
  const read = () => queryClient.fetchQuery(myRoleQuery.options(workspaceId));
  // Nothing on screen watches this read, so a change to the viewer's access drops it with everything kept; asked again, it answers.
  const role = await read().catch((error: unknown) => {
    if (isCancelledError(error)) return read();
    throw error;
  });
  return projectPermissions(role, undefined).includes(AREA_PERMISSION.tickets);
};

// The router moves in an effect, so a step taken before the last one has mounted opens a second set of tabs over the first.
const routerSettled = () => new Promise((resolve) => setTimeout(resolve, 0));

// A list not read yet repairs a wrong pick once it is. A kept one may be older than an invitation accepted since, so only
// one read now says the viewer has left.
const hasLeft = async (workspaceId: string): Promise<boolean> => {
  const lacks = (list: Workspace[]) => list.every((workspace) => workspace.id !== workspaceId);
  const kept = queryClient.getQueryData(workspacesQuery.options().queryKey);
  if (!kept || !lacks(kept)) return false;
  return lacks(await queryClient.fetchQuery({ ...workspacesQuery.options(), staleTime: 0 }).catch(() => kept));
};

type Navigation = ReturnType<typeof useNavigationContainerRef>;

// Every screen reads the selected workspace, so a notice from another one selects its own first; the tabs go back to their
// roots as on a switch by hand, so no screen of the workspace left is under the one opened.
const enterWorkspace = async (workspaceId: string, navigation: Navigation): Promise<void> => {
  const { selectedWorkspaceId, selectWorkspace } = useWorkspaceStore.getState();
  if (!workspaceId || workspaceId === selectedWorkspaceId || (await hasLeft(workspaceId))) return;
  selectWorkspace(workspaceId);
  await routerSettled();
  const app = navigation.getRootState()?.routes[0]?.state;
  if (!app?.key) return;
  navigation.dispatch({ type: "RESET", payload: { index: 0, routes: [{ name: "(tabs)", state: { routes: [{ name: "inbox" }] } }] }, target: app.key });
  await routerSettled();
};

// Tapping only navigates; the mark-read call stays where the Inbox already makes it.
const openNotification = async (notificationId: string, router: ImperativeRouter, navigation: Navigation): Promise<void> => {
  router.push("/inbox" as Href);
  const notification = await findNotification(queryClient, notificationId);
  if (!notification) return;
  await enterWorkspace(notification.workspace_id, navigation);
  // Only a route under the Board depends on the viewer's role; anything else opens without reading it.
  const ticketsReadable = BOARD_SUBJECTS.has(notification.subject_type) && (await canReadTickets(notification.workspace_id));
  const target = noticeRoute(notification, ticketsReadable);
  const ticket = noticeTicket(notification);
  if (target && ticket) void queryClient.prefetchQuery(ticketQuery.options(ticket, ""));
  if (target) router.push(target, { withAnchor: true });
};

const notificationIdFrom = (response: Notifications.NotificationResponse): string | undefined => {
  const id = response.notification.request.content.data?.notification_id;
  return typeof id === "string" ? id : undefined;
};

// Handles both a cold start (app opened by the tap) and a warm tap while the app is already running.
export const usePushNotificationRouting = (): void => {
  const router = useRouter();
  const navigation = useNavigationContainerRef();

  useEffect(() => {
    const handle = (response: Notifications.NotificationResponse) => {
      // A question's button pressed while the app is open answers in place; the task handles it while the app is away.
      if (response.actionIdentifier !== Notifications.DEFAULT_ACTION_IDENTIFIER) return void answerFromAction(response);
      const notificationId = notificationIdFrom(response);
      if (notificationId) void openNotification(notificationId, router, navigation);
    };

    const initial = Notifications.getLastNotificationResponse();
    if (initial) {
      handle(initial);
      Notifications.clearLastNotificationResponse();
    }

    const subscription = Notifications.addNotificationResponseReceivedListener(handle);
    return () => subscription.remove();
  }, [router, navigation]);
};
