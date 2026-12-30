import { eventFixtures, TOPICS } from "@otal-labs/nexul-sdk/events";
import { burstQuietMs } from "@nexul/client-core/afterBurst";
import { focusManager, QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react-native";
import { readdirSync } from "node:fs";
import { join } from "node:path";
import type { ReactNode } from "react";
import { AppState, type AppStateStatus } from "react-native";

import { api } from "@/api/client";
import { getMeKey } from "@/hooks/AuthHooks";
import { getAutomationKey, getAutomationsKey } from "@/hooks/AutomationHooks";
import { getDueTicketsKey, getMeetingKey, getMeetingsKey } from "@/hooks/CalendarHooks";
import type { Conversation } from "@nexul/client-core/chat";
import { getChatConversationsKey, getChatMessagesKey, getChatUnreadKey } from "@/hooks/ChatHooks";
import { getComputersKey } from "@/hooks/ComputerHooks";
import { getDeployKey, getDeployLogKey } from "@/hooks/DeployHooks";
import { getDocChangeRequestsKey } from "@/hooks/DocChangeHooks";
import { getDocClarificationKey, getDocKey, getDocsKey } from "@/hooks/DocHooks";
import { getDocTrashKey } from "@/hooks/DocTrashHooks";
import { getMemoryProposalsKey } from "@/hooks/MemoryProposalHooks";
import { getNotificationsKey, getUnreadCountKey } from "@/hooks/NotificationHooks";
import { getWorkspacePeopleKey } from "@/hooks/PeopleHooks";
import { getReleaseKey, getReleasesKey, getTicketReleaseKey } from "@/hooks/ReleaseHooks";
import { getProjectReposKey } from "@/hooks/SecretScanHooks";
import { getSessionsKey } from "@/hooks/SessionHooks";
import { getStackKey, getStacksKey, getStackServicesKey } from "@/hooks/StackHooks";
import { getProjectStatusesKey } from "@/hooks/StatusHooks";
import { getTicketKey, getTicketsByProjectKey } from "@/hooks/TicketHooks";
import { dispatch, useLiveEvents } from "@/hooks/useLiveEvents";
import { getMyRoleKey, getWorkspacesKey } from "@/hooks/WorkspaceHooks";
import { liveQueries } from "@/lib/liveQuery";
import type { Message } from "@/models/Chat";
import { useSessionStore } from "@/stores/sessionStore";

jest.mock("expo-secure-store", () => ({ getItem: () => null, setItem: jest.fn(), deleteItemAsync: jest.fn() }));
jest.mock("@/api/client", () => ({ api: { post: jest.fn(() => Promise.resolve({ ticket: "wst_a" })) } }));

// A socket opens once its ticket arrives, a few promise turns after the connect.
const settle = () =>
  act(async () => {
    for (let i = 0; i < 5; i++) await Promise.resolve();
  });

describe("dispatch", () => {
  test("notification.created invalidates the notification list and the unread count", () => {
    const client = new QueryClient();
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

    dispatch(client)({ topic: "notification.created", type: "event", payload: {} });

    expect(invalidate).toHaveBeenCalledWith({ queryKey: [getNotificationsKey] });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: [getUnreadCountKey] });
  });

  test.each(["doc.trashed", "doc.restored", "service.deleted", "ticket.deleted", "memory.deleted"])("a burst of %s reads the inbox and its badge once", (topic) => {
    jest.useFakeTimers();
    try {
      const client = new QueryClient();
      const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();
      const reads = () => invalidate.mock.calls.map(([filter]) => filter?.queryKey?.[0]).filter((key) => key === getNotificationsKey || key === getUnreadCountKey);
      for (const id of ["x-1", "x-2"]) dispatch(client)({ topic, type: "event", payload: { id, project_id: "p-1", workspace_id: "ws-1", doc: { id, project_id: "p-1" } } });

      jest.advanceTimersByTime(burstQuietMs);

      expect(reads().sort()).toEqual([getNotificationsKey, getUnreadCountKey]);
    } finally {
      jest.useRealTimers();
    }
  });

  test("moving twenty tickets to another category reads the board once, and only that project's", () => {
    jest.useFakeTimers();
    try {
      const client = new QueryClient();
      const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();
      const boards = () => invalidate.mock.calls.map(([filter]) => filter?.queryKey).filter((key) => key?.[0] === getTicketsByProjectKey);
      for (let i = 0; i < 20; i++) dispatch(client)({ topic: "ticket.category_changed", type: "event", payload: { ticket_id: `t-${i}`, category_id: "c-2", project_id: "p-1" } });

      jest.advanceTimersByTime(burstQuietMs);

      expect(boards()).toEqual([[getTicketsByProjectKey, "p-1"]]);
    } finally {
      jest.useRealTimers();
    }
  });

  test("a channel's members changing refetches the conversation list and the unread counts", () => {
    const client = new QueryClient();
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

    dispatch(client)({ topic: "chat.conversation.members_changed", type: "event", payload: { conversation_id: "c1" } });

    expect(invalidate).toHaveBeenCalledWith({ queryKey: [getChatConversationsKey] });
    expect(invalidate).toHaveBeenCalledWith({ queryKey: [getChatUnreadKey] });
  });

  test.each(["access.grant.changed", "workspace.member.updated"])(
    "%s naming the viewer refetches every open read, and naming someone else refetches none",
    (topic) => {
      const client = new QueryClient();
      client.setQueryData([getMeKey], { user: { id: "u1", login: "oscar", name: "Oscar" } });
      const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

      dispatch(client)({ topic, type: "event", payload: { resource_type: "project", resource_id: "p1", user_id: "u2" } });
      expect(invalidate).not.toHaveBeenCalledWith();

      dispatch(client)({ topic, type: "event", payload: { resource_type: "project", resource_id: "p1", user_id: "u1" } });
      expect(invalidate).toHaveBeenCalledWith();
    },
  );

  test("a grant frame that names no person refetches every open read only for a holder of the role it names", () => {
    const client = new QueryClient();
    client.setQueryData([getMyRoleKey, "ws-2"], { role_name: "Client", permissions: [], roles: [{ id: "r-client", name: "Client", is_owner: false }] });
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();
    const frame = (roleID: string) => ({
      topic: "access.grant.changed",
      type: "event",
      payload: { resource_type: "project", resource_id: "p1", target: "role", user_id: "", role_id: roleID },
    });

    dispatch(client)(frame("r-other"));
    expect(invalidate).not.toHaveBeenCalledWith();

    dispatch(client)(frame("r-client"));
    expect(invalidate).toHaveBeenCalledWith();
  });

  test("a save of the Access page refetches every open read", () => {
    const client = new QueryClient();
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

    dispatch(client)({ topic: "access.grant.changed", type: "event", payload: { resource_type: "workspace", resource_id: "ws-1", target: "role", user_id: "" } });

    expect(invalidate).toHaveBeenCalledWith();
  });

  // A frame names the change, so an open thread updates without downloading its page of messages again.
  const message = (id: string, body: string): Message => ({
    id,
    conversation_id: "c1",
    author_id: "u2",
    author_kind: "user",
    body,
    mentions: null,
    created_at: "2026-10-09T10:00:00Z",
    updated_at: "2026-10-09T10:00:00Z",
  });
  const first = { ...message("m1", "hello"), reactions: [{ emoji: "👍", user_ids: ["u1"] }] };

  test.each([
    ["chat.message.created", { message: message("m2", "new") }, [first, message("m2", "new")]],
    ["chat.message.updated", { message: { ...first, body: "edited" } }, [{ ...first, body: "edited" }]],
    [
      "chat.message.deleted",
      { conversation_id: "c1", message_id: "m1", deleted_at: "2026-10-09T11:00:00Z" },
      [{ ...first, deleted_at: "2026-10-09T11:00:00Z" }],
    ],
    [
      "chat.message.reactions_changed",
      { conversation_id: "c1", message_id: "m1", user_id: "u2", emoji: "👍", reacted: true },
      [{ ...first, reactions: [{ emoji: "👍", user_ids: ["u1", "u2"] }] }],
    ],
  ])("%s patches the cached thread instead of refetching it", (topic, payload, want) => {
    const client = new QueryClient();
    client.setQueryData([getChatMessagesKey, "c1"], [first]);
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

    dispatch(client)({ topic, type: "event", payload });

    expect(client.getQueryData([getChatMessagesKey, "c1"])).toEqual(want);
    expect(invalidate.mock.calls.flatMap(([filters]) => filters?.queryKey ?? [])).not.toContain(getChatMessagesKey);
  });

  test("a message becomes its conversation's last line in the cached list, which is not downloaded again", () => {
    const client = new QueryClient();
    const quiet = { id: "c1", workspace_id: "ws-1", kind: "channel", created_by: "u1", created_at: "", updated_at: "" };
    client.setQueryData([getChatConversationsKey, "ws-1"], [quiet, { ...quiet, id: "c2" }]);

    dispatch(client)({
      topic: "chat.message.created",
      type: "event",
      payload: { workspace_id: "ws-1", message: { id: "m1", conversation_id: "c1", body: "**Deployed** to staging", author_id: "u2", author_kind: "user", created_at: "2026-09-28T10:00:00Z" } },
    });

    const [spoken, other] = client.getQueryData<Conversation[]>([getChatConversationsKey, "ws-1"]) ?? [];
    expect(spoken).toMatchObject({ last_message: "Deployed to staging", last_message_at: "2026-09-28T10:00:00Z", last_author_id: "u2", last_author_kind: "user" });
    expect(other).toEqual({ ...quiet, id: "c2" });
    expect(client.getQueryState([getChatConversationsKey, "ws-1"])?.isInvalidated).toBe(false);
  });

  test("doc.updated retitles the doc's thread in the cached conversation list instead of refetching it", () => {
    const client = new QueryClient();
    const thread = { id: "c9", workspace_id: "ws-1", kind: "doc_thread", doc_id: "rec-1", doc_title: "Spec", created_by: "u1", created_at: "", updated_at: "" };
    client.setQueryData([getChatConversationsKey, "ws-1"], [thread]);
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();

    dispatch(client)({ topic: "doc.updated", type: "event", payload: { doc: { id: "rec-1", title: "Runbook", version: 2 } } });

    expect(client.getQueryData([getChatConversationsKey, "ws-1"])).toEqual([{ ...thread, doc_title: "Runbook" }]);
    expect(invalidate.mock.calls.flatMap(([filters]) => filters?.queryKey ?? [])).not.toContain(getChatConversationsKey);
  });

  // Each record opened or listed caches its own detail query, so a frame refetches only the one it names.
  test.each([
    ["ticket.deleted", { id: "rec-1", title: "Gone" }, [getTicketKey]],
    ["ticket.project_changed", { ticket_id: "rec-1", project_id: "p-2", previous_project_id: "p-1" }, [getTicketKey]],
    ["meeting.updated", { meeting: { id: "rec-1", workspace_id: "ws-1" } }, [getMeetingKey]],
    ["meeting.cancelled", { meeting: { id: "rec-1", workspace_id: "ws-1" } }, [getMeetingKey]],
    ["meeting.restored", { meeting: { id: "rec-1", workspace_id: "ws-1" } }, [getMeetingKey]],
    ["meeting.replied", { meeting_id: "rec-1", workspace_id: "ws-1" }, [getMeetingKey]],
    ["doc.updated", { doc: { id: "rec-1", title: "Spec", version: 2 } }, [getDocKey]],
    ["doc.trashed", { id: "rec-1", project_id: "p-1", purge_at: "2027-01-09T00:00:00Z" }, [getDocKey]],
    ["doc.restored", { doc: { id: "rec-1", project_id: "p-1" }, folder_gone: false }, [getDocKey, getDocClarificationKey]],
    ["doc.clarification.answer_saved", { doc: { id: "rec-1", project_id: "p-1", title: "Spec" }, round: 1, question_id: "q-1" }, [getDocClarificationKey]],
    ["doc.change_proposed", { doc: { id: "rec-1", project_id: "p-1", title: "Spec" }, change_request_id: "cr-1", state: "open", proposed_by: "u1" }, [getDocChangeRequestsKey]],
    ["doc.change_accepted", { doc: { id: "rec-1", project_id: "p-1", title: "Spec" }, change_request_id: "cr-1", state: "accepted", proposed_by: "u1" }, [getDocChangeRequestsKey]],
    ["doc.change_declined", { doc: { id: "rec-1", project_id: "p-1", title: "Spec" }, change_request_id: "cr-1", state: "declined", proposed_by: "u1" }, [getDocChangeRequestsKey]],
    ["deploy.updated", { id: "rec-1", status: "running" }, [getDeployKey, getDeployLogKey]],
  ])("%s refetches only the record it names", (topic, payload, keys) => {
    const client = new QueryClient();
    keys.forEach((key) => {
      client.setQueryData([key, "rec-1"], { id: "rec-1" });
      client.setQueryData([key, "rec-2"], { id: "rec-2" });
    });

    dispatch(client)({ topic, type: "event", payload });

    keys.forEach((key) => {
      expect(client.getQueryState([key, "rec-1"])?.isInvalidated).toBe(true);
      expect(client.getQueryState([key, "rec-2"])?.isInvalidated).toBe(false);
    });
  });

  // Up to four log batches a second reach an open deploy, each with the status it already shows.
  test("a deploy's log batch refetches its log and leaves the deploy itself alone", () => {
    const client = new QueryClient();
    client.setQueryData([getDeployKey, "rec-1"], { id: "rec-1", status: "running" });
    client.setQueryData([getDeployLogKey, "rec-1"], []);

    dispatch(client)({ topic: "deploy.updated", type: "event", payload: { id: "rec-1", status: "running" } });

    expect(client.getQueryState([getDeployKey, "rec-1"])?.isInvalidated).toBe(false);
    expect(client.getQueryState([getDeployLogKey, "rec-1"])?.isInvalidated).toBe(true);
  });

  test("a doc save refetches that doc's change requests only while some are open", () => {
    const client = new QueryClient();
    client.setQueryData([getDocChangeRequestsKey, "rec-1"], { open: 1, can_decide: true, items: [] });
    client.setQueryData([getDocChangeRequestsKey, "rec-2"], { open: 0, can_decide: true, items: [] });
    client.setQueryData([getDocChangeRequestsKey, "rec-3"], { open: 1, can_decide: true, items: [] });

    dispatch(client)({ topic: "doc.updated", type: "event", payload: { doc: { id: "rec-1", title: "Spec", version: 2 } } });
    dispatch(client)({ topic: "doc.updated", type: "event", payload: { doc: { id: "rec-2", title: "Spec", version: 2 } } });

    expect(client.getQueryState([getDocChangeRequestsKey, "rec-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getDocChangeRequestsKey, "rec-2"])?.isInvalidated).toBe(false);
    expect(client.getQueryState([getDocChangeRequestsKey, "rec-3"])?.isInvalidated).toBe(false);
  });

  // The frame carries the whole ticket, so each view holding it takes the copy, however a link opened it.
  test("a ticket frame writes its copy into every view of that ticket and no other, refetching nothing", () => {
    const client = new QueryClient();
    const ticket = (id: string, title: string, at: string) => ({ id, project_id: "p-1", title, body: "", updated_at: at });
    client.setQueryData([getTicketKey, "WEB-12", "acme"], ticket("t-1", "Old", "2026-11-25T10:00:00Z"));
    client.setQueryData([getTicketKey, "WEB-13", "acme"], ticket("t-2", "Other", "2026-11-25T10:00:00Z"));
    const invalidate = jest.spyOn(client, "invalidateQueries");

    dispatch(client)({ topic: "ticket.updated", type: "event", payload: { ticket: { ...ticket("t-1", "New", "2026-11-25T10:01:00Z"), body: "b" } } });

    expect(client.getQueryData([getTicketKey, "WEB-12", "acme"])).toMatchObject({ title: "New", body: "b" });
    expect(client.getQueryData([getTicketKey, "WEB-13", "acme"])).toMatchObject({ title: "Other" });
    expect(invalidate.mock.calls.flatMap(([filters]) => filters?.queryKey ?? [])).not.toContain(getTicketKey);
  });

  // A frame can trail a newer copy the viewer's own save already wrote.
  test("a ticket frame older than the copy shown leaves it alone", () => {
    const client = new QueryClient();
    const shown = { id: "t-1", project_id: "p-1", title: "Saved", body: "", updated_at: "2026-11-25T10:05:00Z" };
    client.setQueryData([getTicketKey, "t-1", ""], shown);

    dispatch(client)({ topic: "ticket.updated", type: "event", payload: { ticket: { ...shown, title: "Stale", updated_at: "2026-11-25T10:00:00Z" } } });

    expect(client.getQueryData([getTicketKey, "t-1", ""])).toBe(shown);
  });

  // A query cached with an Infinity stale time only refreshes when a pushed topic invalidates it.
  const referenceKeys: [string, string, unknown][] = [
    [getMeKey, "account.profile_updated", { account_id: "u2" }],
    [getWorkspacePeopleKey, "account.profile_updated", { account_id: "u2" }],
    [getWorkspacesKey, "workspace.updated", { workspace_id: "ws-1", name: "Acme", slug: "acme" }],
    [getWorkspacesKey, "workspace.archived", { workspace_id: "ws-1", name: "Acme", slug: "acme", user_ids: ["u1"] }],
    [getWorkspacesKey, "workspace.restored", { workspace_id: "ws-1", name: "Acme", slug: "acme", user_ids: ["u1"] }],
    [getMyRoleKey, "role.updated", { role_id: "r1", workspace_id: "ws-1" }],
  ];

  test.each(referenceKeys)("%s never goes stale on its own, so %s refreshes it", (key, topic, payload) => {
    const client = new QueryClient();
    client.setQueryData([key, "ws-1"], {});

    dispatch(client)({ topic, type: "event", payload });

    expect(client.getQueryState([key, "ws-1"])?.isInvalidated).toBe(true);
  });

  // Each frame finds its entry from the payload, so a frame about one workspace, project or thread leaves the others alone.
  test.each([
    ["chat.conversation.deleted", { conversation_id: "c1", workspace_id: "ws-1", kind: "channel", name: "x" }, getChatMessagesKey, "c1", "c2"],
    ["chat.conversation.members_changed", { conversation_id: "c1", workspace_id: "ws-1" }, getChatUnreadKey, "ws-1", "ws-2"],
    ["chat.message.created", { message: { id: "m1", conversation_id: "c1" }, workspace_id: "ws-1" }, getChatUnreadKey, "ws-1", "ws-2"],
    ["role.updated", { role_id: "r1", workspace_id: "ws-1" }, getMyRoleKey, "ws-1", "ws-2"],
    ["meeting.created", { meeting: { id: "m-1", workspace_id: "ws-1" } }, getMeetingsKey, "ws-1", "ws-2"],
    ["meeting.updated", { meeting: { id: "m-1", workspace_id: "ws-1" } }, getMeetingsKey, "ws-1", "ws-2"],
    ["meeting.cancelled", { meeting: { id: "m-1", workspace_id: "ws-1" } }, getMeetingsKey, "ws-1", "ws-2"],
    ["meeting.restored", { meeting: { id: "m-1", workspace_id: "ws-1" } }, getMeetingsKey, "ws-1", "ws-2"],
    ["meeting.replied", { meeting_id: "m-1", workspace_id: "ws-1" }, getMeetingsKey, "ws-1", "ws-2"],
    ["workspace.member.removed", { user_id: "u2", workspace_id: "ws-1" }, getWorkspacePeopleKey, "ws-1", "ws-2"],
    ["ticket.status_changed", { ticket: { id: "t-1", project_id: "p-1" }, from: "a", to: "b" }, getTicketsByProjectKey, "p-1", "p-2"],
    ["status.updated", { status: { id: "st-1", project_id: "p-1" } }, getProjectStatusesKey, "p-1", "p-2"],
    ["doc.created", { doc: { id: "d1", project_id: "p-1", title: "Spec", version: 1 } }, getDocsKey, "p-1", "p-2"],
    ["doc.trashed", { id: "d1", project_id: "p-1", purge_at: "2027-01-17T00:00:00Z" }, getDocTrashKey, "p-1", "p-2"],
    ["doc.restored", { doc: { id: "d1", project_id: "p-1" }, folder_gone: false }, getDocTrashKey, "p-1", "p-2"],
    ["service.container_stopped", { stack_id: "s-1", service: "web" }, getStackKey, "s-1", "s-2"],
    ["service.container_recovered", { stack_id: "s-1", service: "web" }, getStackKey, "s-1", "s-2"],
    ["service.degraded_started", { stack_id: "s-1", service: "web" }, getStackKey, "s-1", "s-2"],
    ["stack.error_rate_crossed", { stack_id: "s-1", episode_id: "e-1" }, getStackKey, "s-1", "s-2"],
    ["stack.error_rate_recovered", { stack_id: "s-1", episode_id: "e-1" }, getStackKey, "s-1", "s-2"],
    ["service.secrets_changed", { stack_id: "s-1", stack_name: "api", variables: ["DB_PASSWORD"] }, getStackKey, "s-1", "s-2"],
    ["service.status_changed", { stack_id: "s-1", service_id: "c-1", service: "web", stopped: true }, getStackServicesKey, "s-1", "s-2"],
    ["service.updated", { stack: { id: "s-1", project_id: "p-1" } }, getStackKey, "s-1", "s-2"],
  ])("%s refetches only the entry its payload names", (topic, payload, key, named, other) => {
    const client = new QueryClient();
    client.setQueryData([key, named], []);
    client.setQueryData([key, other], []);

    dispatch(client)({ topic, type: "event", payload });

    expect(client.getQueryState([key, named])?.isInvalidated).toBe(true);
    expect(client.getQueryState([key, other])?.isInvalidated).toBe(false);
  });

  test("machine.updated refetches the stack list and the open stack, which carry its name", () => {
    const client = new QueryClient();
    client.setQueryData([getStacksKey, "ws-1"], []);
    client.setQueryData([getStackKey, "s-1"], {});

    dispatch(client)({ topic: "machine.updated", type: "event", payload: { machine_id: "m-1" } });

    expect(client.getQueryState([getStacksKey, "ws-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getStackKey, "s-1"])?.isInvalidated).toBe(true);
  });

  // Changes made on the web while the phone's screen is open: each frame names what changed, and only that is read again.
  test.each([
    ["service.created", { stack: { id: "s-2" } }, [[getStacksKey, "ws-1"]], []],
    ["service.updated", { stack: { id: "s-1" } }, [[getStacksKey, "ws-1"]], []],
    ["service.deleted", { id: "s-1" }, [[getStacksKey, "ws-1"]], []],
    [
      "release.deleted",
      { release: { id: "r-1", project_id: "p-1" } },
      [[getReleasesKey, "p-1"], [getReleaseKey, "r-1"], [getTicketReleaseKey, "t-1"]],
      [[getReleasesKey, "p-2"], [getReleaseKey, "r-2"], [getTicketReleaseKey, "t-2"]],
    ],
    [
      "ticket.category_changed",
      { ticket_id: "t-1", category_id: "c-2", project_id: "p-1" },
      [[getTicketKey, "t-1", ""]],
      [[getTicketKey, "t-2", ""]],
    ],
    ["automation.changed", { workspace_id: "ws-1", automation_id: "a-1" }, [[getAutomationsKey, "ws-1"], [getAutomationKey, "a-1"]], [[getAutomationsKey, "ws-2"], [getAutomationKey, "a-2"]]],
    ["project.updated", { project_id: "p-1", repositories: true }, [[getProjectReposKey, "p-1"]], [[getProjectReposKey, "p-2"]]],
    ["project.updated", { project_id: "p-1", name: "Renamed" }, [], [[getProjectReposKey, "p-1"]]],
    ["computer.removed", { computer_id: "c-1", user_id: "u-1" }, [[getComputersKey]], []],
    ["session.created", { session_id: "se-2" }, [[getSessionsKey]], []],
    ["session.revoked", { session_id: "se-1" }, [[getSessionsKey]], []],
  ])("%s refetches what %j changed and nothing else", (topic, payload, changed, untouched) => {
    const client = new QueryClient();
    // A cached entry is what it is keyed by, but for a ticket's release: t-1 is in r-1, t-2 in r-2.
    for (const key of [...changed, ...untouched]) client.setQueryData(key, { id: String(key[1]).replace(/^t-/, key[0] === getTicketReleaseKey ? "r-" : "t-") });

    dispatch(client)({ topic, type: "event", payload });

    expect(changed.filter((key) => !client.getQueryState(key)?.isInvalidated)).toEqual([]);
    expect(untouched.filter((key) => client.getQueryState(key)?.isInvalidated)).toEqual([]);
  });

  test("ticket.project_changed refetches the board the ticket left and the one it joined, and no other project's", () => {
    const client = new QueryClient();
    ["p-1", "p-2", "p-3"].forEach((projectId) => client.setQueryData([getTicketsByProjectKey, projectId], []));

    dispatch(client)({ topic: "ticket.project_changed", type: "event", payload: { ticket_id: "t-1", project_id: "p-2", previous_project_id: "p-1" } });

    expect(client.getQueryState([getTicketsByProjectKey, "p-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getTicketsByProjectKey, "p-2"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getTicketsByProjectKey, "p-3"])?.isInvalidated).toBe(false);
  });

  test.each(["memory.proposed", "memory_proposal.accepted", "memory_proposal.dismissed"])("%s refetches its project's open proposals and no other project's", (topic) => {
    const client = new QueryClient();
    ["p-1", "p-2"].forEach((projectId) => client.setQueryData([getMemoryProposalsKey, projectId], []));

    dispatch(client)({ topic, type: "event", payload: { proposal_id: "mp-1", project_id: "p-1" } });

    expect(client.getQueryState([getMemoryProposalsKey, "p-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getMemoryProposalsKey, "p-2"])?.isInvalidated).toBe(false);
  });

  test.each([
    ["a channel refetches only its workspace's list", "channel", false],
    ["a DM refetches every workspace's list, since it shows wherever all its people belong", "dm", true],
  ])("a new conversation: %s", (_, kind, everyList) => {
    const client = new QueryClient();
    client.setQueryData([getChatConversationsKey, "ws-1"], []);
    client.setQueryData([getChatConversationsKey, "ws-2"], []);

    dispatch(client)({ topic: "chat.conversation.created", type: "event", payload: { conversation: { id: "c1", workspace_id: "ws-1", kind } } });

    expect(client.getQueryState([getChatConversationsKey, "ws-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getChatConversationsKey, "ws-2"])?.isInvalidated).toBe(everyList);
  });

  test.each([
    ["rereads the conversation lists when one shows its thread", "t-1", true],
    ["leaves them alone when none does", "t-9", false],
  ])("a moved ticket %s", (_, ticketId, reread) => {
    const client = new QueryClient();
    client.setQueryData([getChatConversationsKey, "ws-1"], [{ id: "c1", kind: "ticket_thread", ticket_id: "t-1", workspace_id: "ws-1" }]);
    client.setQueryData([getChatConversationsKey, "ws-2"], []);

    dispatch(client)({ topic: "ticket.project_changed", type: "event", payload: { ticket_id: ticketId, project_id: "p-2", previous_project_id: "p-1" } });

    expect(client.getQueryState([getChatConversationsKey, "ws-1"])?.isInvalidated).toBe(reread);
    expect(client.getQueryState([getChatConversationsKey, "ws-2"])?.isInvalidated).toBe(reread);
  });

  // A DM lists in every workspace its people share, so its message moves each one's unread counts.
  test("a DM's message refetches every workspace's unread counts", () => {
    const client = new QueryClient();
    client.setQueryData([getChatUnreadKey, "ws-1"], {});
    client.setQueryData([getChatUnreadKey, "ws-2"], {});

    dispatch(client)({
      topic: "chat.message.created",
      type: "event",
      payload: { message: { id: "m1", conversation_id: "c1" }, workspace_id: "ws-1", members_only: true },
    });

    expect(client.getQueryState([getChatUnreadKey, "ws-1"])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getChatUnreadKey, "ws-2"])?.isInvalidated).toBe(true);
  });

  test.each(["ticket.created", "ticket.updated", "ticket.deleted", "ticket.project_changed"])("%s refetches the agenda's due tickets, which a ticket frame can't tie to a workspace", (topic) => {
    const client = new QueryClient();
    client.setQueryData([getDueTicketsKey, "ws-1", "2026-10-24", "2026-11-22"], { items: [] });

    dispatch(client)({ topic, type: "event", payload: { ticket: { id: "t-1", project_id: "p-1" }, id: "t-1", project_id: "p-1" } });

    expect(client.getQueryState([getDueTicketsKey, "ws-1", "2026-10-24", "2026-11-22"])?.isInvalidated).toBe(true);
  });

  test("a frame that names no record refetches every cached one, rather than none", () => {
    const client = new QueryClient();
    client.setQueryData([getTicketKey, "t-1", ""], { id: "t-1" });
    client.setQueryData([getTicketKey, "t-2", ""], { id: "t-2" });

    dispatch(client)({ topic: "ticket.updated", type: "event", payload: { ticket: {} } });

    expect(client.getQueryState([getTicketKey, "t-1", ""])?.isInvalidated).toBe(true);
    expect(client.getQueryState([getTicketKey, "t-2", ""])?.isInvalidated).toBe(true);
  });
});

class FakeSocket {
  static all: FakeSocket[] = [];
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  readyState = 0;
  close = jest.fn();

  constructor(readonly url: string) {
    FakeSocket.all.push(this);
  }

  open() {
    this.readyState = 1;
    this.onopen?.({});
  }
}

describe("useLiveEvents", () => {
  let appStateListeners: ((status: AppStateStatus) => void)[] = [];
  const appStateChange = (status: AppStateStatus) => appStateListeners.forEach((listener) => listener(status));

  beforeEach(() => {
    jest.useFakeTimers();
    jest.spyOn(Math, "random").mockReturnValue(0);
    Object.assign(AppState, { currentState: "active" });
    appStateListeners = [];
    jest.spyOn(AppState, "addEventListener").mockImplementation((_, listener) => {
      appStateListeners.push(listener as (status: AppStateStatus) => void);
      return { remove: jest.fn() };
    });
    FakeSocket.all = [];
    global.WebSocket = FakeSocket as unknown as typeof WebSocket;
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_a");
  });

  afterEach(() => {
    jest.useRealTimers();
    jest.restoreAllMocks();
  });

  const mount = async () => {
    const client = new QueryClient();
    const invalidate = jest.spyOn(client, "invalidateQueries").mockResolvedValue();
    await renderHook(() => useLiveEvents(), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await settle();
    return invalidate;
  };

  test("a dropped socket reconnects and refetches every open read, since the frames sent meanwhile are lost", async () => {
    const invalidate = await mount();
    FakeSocket.all[0]?.open();
    expect(invalidate).not.toHaveBeenCalled();

    jest.spyOn(console, "warn").mockImplementation(() => undefined);
    await act(async () => {
      FakeSocket.all[0]?.onclose?.({});
      jest.advanceTimersByTime(500);
    });
    await settle();
    FakeSocket.all[1]?.open();

    expect(FakeSocket.all[1]?.url).toBe("wss://nexul.example.com/ws/events?ticket=wst_a");
    expect(invalidate).toHaveBeenCalledWith();
  });

  test("the background closes the socket and the foreground opens a new one, leaving the refetch to the focus manager", async () => {
    const invalidate = await mount();
    FakeSocket.all[0]?.open();

    await act(async () => appStateChange("background"));
    expect(FakeSocket.all[0]?.close).toHaveBeenCalled();
    await act(async () => appStateChange("active"));
    await settle();
    FakeSocket.all[1]?.open();

    expect(FakeSocket.all).toHaveLength(2);
    expect(invalidate).not.toHaveBeenCalled();
  });

  // The server sends a socket what changed since its ticket, so a read that went out before the ticket could miss a change.
  test("a return to the front asks for the socket's ticket before it reads, even when the reads' listener comes first", async () => {
    jest.useRealTimers();
    appStateListeners.push((status) => focusManager.setFocused(status === "active"));
    const sent: string[] = [];
    jest.mocked(api.post).mockImplementation(async () => {
      sent.push("ticket");
      return { ticket: "wst_a" };
    });
    const client = new QueryClient();
    await renderHook(() => (useLiveEvents(), useQuery({ queryKey: ["board"], queryFn: async () => sent.push("read"), notifyOnChangeProps: [] })), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await act(async () => appStateChange("background"));
    sent.length = 0;

    await act(async () => appStateChange("active"));

    await waitFor(() => expect(sent).toEqual(["ticket", "read"]));
    focusManager.setFocused(undefined);
  });
});

// Every definition registers as its module loads, so loading every hooks module gives the whole declaration table.
readdirSync(__dirname)
  .filter((file) => /Hooks\.tsx$/.test(file))
  .forEach((file) => jest.requireActual(join(__dirname, file)));

// Derived from the definitions: a catalog topic touches the cache of exactly the queries that declare it, and no other.
test.each(TOPICS)("%s reaches exactly the queries that declare it", (topic) => {
  const client = new QueryClient();
  const reached = new Set<unknown>();
  jest.spyOn(client, "invalidateQueries").mockImplementation(async (filters) => void reached.add(filters?.queryKey?.[0]));
  jest.spyOn(client, "setQueriesData").mockImplementation((filters) => {
    reached.add(filters.queryKey?.[0]);
    return [];
  });

  // A query may wait for a burst of its topic to end, so the clock runs out before what was reached is read.
  jest.useFakeTimers();
  dispatch(client)({ topic, type: "event", payload: eventFixtures[topic] });
  jest.runOnlyPendingTimers();
  jest.useRealTimers();

  const declared = [...liveQueries()].filter((query) => topic in query.refreshes).map((query) => query.key);
  expect(reached).toEqual(new Set(declared));
});
