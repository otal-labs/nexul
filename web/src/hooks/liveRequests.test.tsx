import { act, render } from "@testing-library/react";
import { focusManager, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { HistoryFieldValue } from "@/components/history/HistoryFieldValue";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useFetchBotwebhooks } from "@/hooks/BotwebhookHooks";
import { useFetchDueTickets } from "@/hooks/CalendarHooks";
import { useFetchCategories, useFetchProjectCategories } from "@/hooks/CategoryHooks";
import { useFetchChatThreadIndicators, useFetchChatUnread, useFetchConversations, useFetchMessages } from "@/hooks/ChatHooks";
import { useFetchComputerSetup } from "@/hooks/ComputerSetupHooks";
import { useFetchDeploy, useFetchDeployLog } from "@/hooks/DeployHooks";
import { useFetchDoc, useFetchDocClarification, useFetchDocs, useFetchDocsByProject } from "@/hooks/DocHooks";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { useFetchHistory } from "@/hooks/HistoryHooks";
import { useFetchInterviewSources } from "@/hooks/InterviewSourceHooks";
import { useFetchMemories, useFetchMemoriesByProject, useFetchMemory, memoryHistoryUrl } from "@/hooks/MemoryHooks";
import { useFetchInbox, useFetchUnreadByWorkspace, useFetchUnreadCount } from "@/hooks/NotificationHooks";
import { useFetchProjectPeople, useFetchWorkspacePeople } from "@/hooks/PeopleHooks";
import { useFetchApplicablePlays, useFetchWorkspacePlays } from "@/hooks/PlayHooks";
import { useFetchProject, useFetchProjectRepos, useFetchProjectTicketCounts, useFetchWorkspaceProjects } from "@/hooks/ProjectHooks";
import { useFetchWorkspaceRoles } from "@/hooks/RoleHooks";
import { useRunnerQueue, useRunners } from "@/hooks/RunnerHooks";
import { useSearchRepositories } from "@/hooks/RepositoryHooks";
import { useFetchShipped } from "@/hooks/ShippedHooks";
import { useFetchStack, useFetchStackDeployHistory, useFetchStackDeploys } from "@/hooks/StackHooks";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import { useFetchTeam } from "@/hooks/TeamHooks";
import { useFetchTicket, useFetchTicketLinks, useFetchTicketsByProject } from "@/hooks/TicketHooks";
import { useFetchStackJobRuns, useFetchStackJobs } from "@/hooks/StackJobHooks";
import { useFetchLane } from "@/hooks/TicketLaneHooks";
import { useFetchBlockers, useFetchTicketLinkSet } from "@/hooks/TicketLinkHooks";
import { useFetchTicketRows, useFetchTicketsOnYou } from "@/hooks/TicketRowHooks";
import { useFetchProjectTicketTypes } from "@/hooks/TicketTypeHooks";
import { useFetchTicketViews } from "@/hooks/TicketViewHooks";
import { useFetchActiveTrails } from "@/hooks/TrailHooks";
import { useEntityActions } from "@/hooks/useEntityActions";
import { useFetchMyRole, useFetchWorkspaces } from "@/hooks/WorkspaceHooks";
import { queryClient } from "@/lib/queryClient";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { mountLive } from "@/test/liveHarness";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));

// What the server answers for the views below; any list not named here is empty.
const server: Record<string, unknown> = {
  "/api/auth/me": { user: { id: "u-me" }, instance_permissions: [] },
  "/api/chat/conversations": [{ id: "c-1", workspace_id: "ws-1", kind: "channel", name: "eng", created_by: "u-me", created_at: "", updated_at: "" }],
  "/api/categories": [{ id: "cat-1", project_id: "p-1", name: "Payments", position: 0, color: "", created_at: "", updated_at: "" }],
  "/api/chat/unread": {},
  "/api/deploys/d-1": { id: "d-1", stack_id: "s-1", status: "healthy" },
  "/api/deploys/d-1/log": [{ seq: 1, ts: 1, phase: "build", text: "Step 1/2" }, { seq: 2, ts: 1, phase: "build", text: "Step 2/2" }],
  "/api/stacks/s-1/deploys?limit=1": { items: [{ id: "d-1", stack_id: "s-1", status: "healthy" }], total: 1, last_healthy: null },
  "/api/stacks/s-2/deploys?limit=1": { items: [], total: 0, last_healthy: null },
  "/api/stacks/s-2/deploys?limit=25&offset=0": { items: [], total: 0, last_healthy: null },
  "/api/runners": [{ id: "r-1", name: "box", connected: true, last_seen: "", running_job: { id: "d-1", kind: "build" }, version: "" }],
  "/api/docs/d-1": { id: "d-1", project_id: "p-1", folder_id: "f-1", title: "Spec", version: 1 },
  "/api/docs": [{ id: "d-1", project_id: "p-1", folder_id: "f-1", title: "Spec", version: 1 }],
  "/api/docs/d-1/clarification": { rounds: [] },
  "/api/memories/m-1": { id: "m-1", project_id: "p-1", title: "Deploys" },
  "/api/memories": [{ id: "m-1", project_id: "p-1", title: "Deploys" }],
  "/api/statuses": [{ id: "st-1", name: "Doing", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" }],
  "/api/tickets/t-1/ticket-links": {
    found_in: null,
    origin_unknown: false,
    bugs_found: [],
    blocked_by: [{ id: "t-2", project_id: "p-1", prefix: "ACME", number: 2, title: "Login", status: "st-1", done: false }],
    blocks: [],
    blocked: true,
    parent: null,
    children: [],
  },
  "/api/tickets": [{ id: "t-1", project_id: "p-1", doc_id: "", category_id: "cat-1", status: "st-1", position: 0, title: "Login", updated_at: "", revision: 1 }],
  "/api/tickets/t-2": { id: "t-2", project_id: "p-1", doc_id: "", category_id: "cat-1", status: "st-1", position: 1, number: 2, title: "Checkout", updated_at: "" },
  "/api/tickets/t-1": { id: "t-1", project_id: "p-1", doc_id: "", category_id: "cat-1", status: "st-1", position: 0, title: "Login", updated_at: "", revision: 1 },
  "/api/projects/p-1/access": { access: [] },
  "/api/projects/p-2/access": { access: [] },
  "/api/projects/p-1/people": { people: [] },
  "/api/projects/p-2/people": { people: [] },
  "/api/tickets/blockers": {},
  "/api/workspaces/ws-1/people": { people: [{ user_id: "u-2", login: "lena", display_name: "Lena", avatar_url: "" }] },
  "/api/workspaces/ws-1/me": { role_name: "Editor", permissions: [] },
  "/api/team": { people: [], roles: [], workspaces: [] },
  "/api/permissions/explain": { effective: [] },
};

const respond = (url: string) => server[url] ?? [];

// Each view stands for a page someone has open while the frame arrives.
const view = (useHooks: () => void) => {
  const View = () => {
    useHooks();
    return null;
  };
  return <View />;
};

const useBoardReads = (projectId: string) => {
  useFetchTicketsByProject(projectId);
  useFetchProjectStatuses(projectId);
  useFetchProjectTicketTypes(projectId);
  useFetchTicketViews(projectId);
  useFetchProjectCategories(projectId);
};

describe("requests a live frame sends", () => {
  beforeEach(() => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  });

  it("refetches only the unread counts when a message lands in an open conversation", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchConversations("ws-1");
        useFetchChatUnread("ws-1");
        useFetchMessages("c-1");
      }),
      respond,
    );
    const message = { id: "m-9", conversation_id: "c-1", author_id: "u-2", author_kind: "user", body: "hi", mentions: null, created_at: "", updated_at: "" };
    expect(await requestsAfter("chat.message.created", { message, workspace_id: "ws-1" })).toEqual(["/api/chat/unread?workspace_id=ws-1"]);
  });

  it("refetches only the message's workspace's list and unread counts for a conversation no list holds yet", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchConversations("ws-1");
        useFetchChatUnread("ws-1");
        useFetchConversations("ws-2");
        useFetchChatUnread("ws-2");
      }),
      respond,
    );
    const message = { id: "m-9", conversation_id: "dm-new", author_id: "u-2", author_kind: "user", body: "hi", mentions: null, created_at: "", updated_at: "" };
    expect((await requestsAfter("chat.message.created", { message, workspace_id: "ws-2" })).sort()).toEqual([
      "/api/chat/conversations?workspace_id=ws-2&kind=channel%2Cvoice_channel%2Cdm%2Cdoc_thread",
      "/api/chat/unread?workspace_id=ws-2",
    ]);
  });

  it("asks for the list once for a ticket thread it leaves out, then only for the unread counts", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchConversations("ws-1");
        useFetchChatUnread("ws-1");
      }),
      respond,
    );
    const message = (id: string) => ({ id, conversation_id: "ticket-thread-1", author_id: "u-2", author_kind: "user", body: "hi", mentions: null, created_at: "", updated_at: "" });
    expect(await requestsAfter("chat.message.created", { message: message("m-1"), workspace_id: "ws-1" })).toHaveLength(2);
    expect(await requestsAfter("chat.message.created", { message: message("m-2"), workspace_id: "ws-1" })).toEqual(["/api/chat/unread?workspace_id=ws-1"]);
  });

  it("refetches the unread counts of every workspace whose list holds a DM, and no list", async () => {
    const dm = { id: "dm-1", workspace_id: "ws-1", kind: "dm", name: "", participant_ids: ["u-me", "u-2"], created_by: "u-me", created_at: "", updated_at: "" };
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchConversations("ws-1");
        useFetchChatUnread("ws-1");
        useFetchConversations("ws-2");
        useFetchChatUnread("ws-2");
      }),
      (url) => (url === "/api/chat/conversations" ? [dm] : respond(url)),
    );
    const message = { id: "m-9", conversation_id: "dm-1", author_id: "u-2", author_kind: "user", body: "hi", mentions: null, created_at: "", updated_at: "" };
    expect((await requestsAfter("chat.message.created", { message, workspace_id: "ws-1" })).sort()).toEqual([
      "/api/chat/unread?workspace_id=ws-1",
      "/api/chat/unread?workspace_id=ws-2",
    ]);
  });

  it("clears a conversation the viewer read elsewhere from every workspace's counts, without a request", async () => {
    const { client, requestsAfter } = await mountLive(
      view(() => {
        useFetchChatUnread("ws-1");
        useFetchChatUnread("ws-2");
      }),
      () => ({ "dm-1": 3, "c-2": 1 }),
    );
    expect(await requestsAfter("chat.conversation.read", { user_id: "u-me", conversation_id: "dm-1", members_only: true })).toEqual([]);
    for (const workspace of ["ws-1", "ws-2"]) expect(client.getQueryData(["getChatUnread", workspace])).toEqual({ "dm-1": 0, "c-2": 1 });
  });

  it("refetches only the unread counts of a deleted message's workspace", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchChatUnread("ws-1");
        useFetchChatUnread("ws-2");
      }),
      respond,
    );
    const deleted = { conversation_id: "c-1", message_id: "m-1", deleted_at: "", workspace_id: "ws-1" };
    expect(await requestsAfter("chat.message.deleted", deleted)).toEqual(["/api/chat/unread?workspace_id=ws-1"]);
  });

  it("drops a deleted conversation from the list without refetching it", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchConversations("ws-1");
        useFetchChatUnread("ws-1");
      }),
      respond,
    );
    const deleted = { conversation_id: "c-1", workspace_id: "ws-1", kind: "channel", name: "eng" };
    expect(await requestsAfter("chat.conversation.deleted", deleted)).toEqual(["/api/chat/unread?workspace_id=ws-1"]);
  });

  it("refetches only the history of the stack a new deploy names, and leaves an open deploy and its log alone", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchDeploy("d-1");
        useFetchDeployLog("d-1");
        useFetchStackDeploys("s-1");
        useFetchStackDeploys("s-2");
        useFetchStackDeployHistory("s-2", false);
      }),
      respond,
    );
    expect((await requestsAfter("deploy.updated", { id: "d-9", status: "pending", stack_id: "s-2" })).sort()).toEqual([
      "/api/stacks/s-2/deploys?limit=1",
      "/api/stacks/s-2/deploys?limit=25&offset=0",
    ]);
  });

  it.each([
    ["a log batch asks only for the log lines after the newest an open deploy holds", "healthy", ["/api/deploys/d-1/log?after=2"]],
    ["a new status asks for the open deploy and its stack's newest one too", "failed", ["/api/deploys/d-1", "/api/deploys/d-1/log?after=2", "/api/stacks/s-1/deploys?limit=1"]],
  ])("%s", async (_name, status, requests) => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchDeploy("d-1");
        useFetchDeployLog("d-1");
        useFetchStackDeploys("s-1");
      }),
      respond,
    );
    expect((await requestsAfter("deploy.updated", { id: "d-1", status, stack_id: "s-1" })).sort()).toEqual(requests);
  });

  it.each(["deploy.build_progress", "deploy.deploy_progress"])("sends nothing on %s for a job the runners list already shows", async (topic) => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useRunners();
        useRunnerQueue();
      }),
      respond,
    );
    expect(await requestsAfter(topic, { id: "d-1", step: 2, total: 5, log: "step 2" })).toEqual([]);
  });

  it("moves a doc to another folder without a request when no inbox row names it", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchInbox();
        useFetchDocs();
        useFetchDocsByProject("p-1");
        useFetchDoc("d-1");
        useFetchDocFolders("p-1");
      }),
      respond,
    );
    const moved = { id: "d-1", project_id: "p-1", folder_id: "f-2", title: "Spec", body: "{}", version: 1, archived: false, locked: false, created_by: "", created_at: "", updated_at: "" };
    expect(await requestsAfter("doc.moved", { doc: moved, from_folder_id: "f-1" })).toEqual([]);
  });

  it("sends nothing for a clarification round on a doc nobody has open", async () => {
    const { requestsAfter } = await mountLive(view(() => useFetchDocClarification("d-1")), respond);
    expect(await requestsAfter("doc.clarification.round_started", { doc: { id: "d-2", project_id: "p-1", title: "Other" }, round: 1 })).toEqual([]);
  });

  it("sends nothing for a play changed in another workspace", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchWorkspacePlays("ws-1");
        useFetchApplicablePlays("ws-1", "p-1", "ticket", undefined);
      }),
      respond,
    );
    const play = { id: "pl-9", workspace_id: "ws-2", label: "Review" };
    expect(await requestsAfter("play.updated", { play })).toEqual([]);
  });

  it("refetches only the workspace's memory list for a memory in another project", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMemories("ws-1");
        useFetchMemoriesByProject("p-1");
        useFetchMemory("m-1");
        useFetchHistory(memoryHistoryUrl("m-1"));
        useFetchInterviewSources("p-1");
      }),
      respond,
    );
    const memory = { id: "m-9", workspace_id: "ws-1", project_id: "p-2", title: "Other", when_to_use: "", always_included: false, footer: false, version: 2, updated_at: "" };
    expect(await requestsAfter("memory.updated", { memory, author_id: "u-2" })).toEqual(["/api/memories?workspace_id=ws-1"]);
  });

  it("renames a board column without a request", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketsByProject("p-1");
        useFetchProjectStatuses("p-1");
        useFetchTicketLinkSet("t-1");
        useFetchBlockers();
      }),
      respond,
    );
    const status = { id: "st-1", project_id: "p-1", name: "Building", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" };
    expect(await requestsAfter("status.updated", { status, previous_kind: "progress" })).toEqual([]);
  });

  it("leaves the link views alone when a column whose board is not open is renamed", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketLinkSet("t-1");
        useFetchBlockers();
      }),
      respond,
    );
    const status = { id: "st-1", project_id: "p-1", name: "Building", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" };
    expect(await requestsAfter("status.updated", { status, previous_kind: "progress" })).toEqual([]);
    expect((await requestsAfter("status.updated", { status: { ...status, kind: "done" }, previous_kind: "progress" })).sort()).toEqual([
      "/api/tickets/blockers",
      "/api/tickets/t-1/ticket-links",
    ]);
  });

  it("moves a ticket to another category without a request", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketsByProject("p-1");
        useFetchTicket("t-1");
      }),
      respond,
    );
    expect(await requestsAfter("ticket.category_changed", { ticket_id: "t-1", category_id: "cat-2", project_id: "p-1", position: 0, revision: 2, updated_at: "2026-10-01T10:00:05Z" })).toEqual([]);
  });

  it("refetches the board it left, the board it joined and the ticket itself when a ticket moves to another project", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketsByProject("p-1");
        useFetchTicketsByProject("p-2");
        useFetchTicket("t-1");
      }),
      respond,
    );
    expect((await requestsAfter("ticket.project_changed", { ticket_id: "t-1", project_id: "p-2", previous_project_id: "p-1" })).sort()).toEqual([
      "/api/tickets/t-1",
      "/api/tickets?project_id=p-1&without=body",
      "/api/tickets?project_id=p-2&without=body",
    ]);
  });

  it("patches the home's rows on a body commit and refetches only its short list on the viewer when a ticket leaves them", async () => {
    const mine = { id: "t-1", project_id: "p-1", number: 1, title: "Login", status: "st-1", developer: "me", developer_id: "u-me", tester: "", tester_id: "", updated_at: "2026-10-01T10:00:00Z" };
    const rows = { items: [mine], total: 1 };
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchProjectStatuses("p-1");
        useFetchTicketsOnYou("p-1");
        useFetchTicketRows("p-1", ["t-1"]);
      }),
      (url, params) => (params?.waiting_on || params?.ids ? rows : respond(url)),
    );
    expect(await requestsAfter("ticket.updated", { ticket: { ...mine, body: "Steps", updated_at: "2026-10-01T10:00:05Z" } })).toEqual([]);
    expect(await requestsAfter("ticket.developer_changed", { ticket: { ...mine, developer: "lena", developer_id: "u-2", updated_at: "2026-10-01T10:00:09Z" } })).toEqual([
      "/api/tickets?project_id=p-1&waiting_on=me&limit=8",
    ]);
  });

  it("refetches only the open project's list when a ticket is created, with a history open that names another ticket", async () => {
    const { requestsAfter } = await mountLive(
      <>
        {view(() => void useFetchTicketsByProject("p-1"))}
        <HistoryFieldValue field="blocked_by" value="t-2" />
      </>,
      respond,
    );
    const created = { id: "t-9", project_id: "p-1", doc_id: "", category_id: "cat-1", status: "st-1", position: 2, number: 9, title: "Refunds", updated_at: "" };
    expect(await requestsAfter("ticket.created", { ticket: created })).toEqual(["/api/tickets?project_id=p-1&without=body"]);
  });

  it("refetches the inbox and badge of a new notice's workspace and the count across workspaces, nothing for another workspace's", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchInbox();
        useFetchUnreadCount();
        useFetchUnreadByWorkspace();
      }),
      respond,
    );
    expect((await requestsAfter("notification.created", { user_ids: ["u-me"], workspace_id: "ws-1", project_id: "p-1" })).sort()).toEqual([
      "/api/notifications/unread-count",
      "/api/notifications/unread-count?workspace_id=ws-1",
      "/api/notifications?workspace_id=ws-1",
    ]);
    expect(await requestsAfter("notification.created", { user_ids: ["u-me"], workspace_id: "ws-2" })).toEqual(["/api/notifications/unread-count"]);
  });

  it("refetches only the active runs of the project a run's state moved in", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchActiveTrails("p-1");
        useFetchActiveTrails("p-2");
      }),
      respond,
    );
    const run = { trail_id: "tr-1", play_id: "pl-1", target_type: "ticket", target_id: "t-9", state: "running", activity: null, ended_at: null, last_error: "", project_id: "p-2", workspace_id: "ws-1" };
    expect(await requestsAfter("play.run", run)).toEqual(["/api/plays/runs/active?target_type=ticket&project_id=p-2"]);
  });

  it("refetches only the lanes a frame's project reaches, a deleted ticket's included where no page shows it", async () => {
    const lane = (id: string) => ({
      items: [{ ticket: { id, project_id: "p-1", number: 1, title: "Login", status: "st-1", updated_at: "" }, lane: "needs_you", reason: "question" }],
      total: 1,
      counts: { needs_you: 1, working: 0, in_review: 0, ready_to_merge: 0 },
    });
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchLane({ projectId: "p-1" }, "needs_you", 100);
        useFetchLane({ projectId: "p-2" }, "needs_you", 100);
        useFetchLane({ workspaceId: "ws-1" }, "working", 5);
      }),
      (url, params) => (url === "/api/tickets/lanes" ? lane(params?.project_id === "p-2" ? "t-2" : "t-1") : respond(url)),
    );
    expect((await requestsAfter("ticket.evidence_changed", { ticket_id: "t-9", project_id: "p-2", cause: "review" })).sort()).toEqual([
      "/api/tickets/lanes?project_id=p-2&lane=needs_you&limit=100",
      "/api/tickets/lanes?workspace_id=ws-1&lane=working&limit=5",
    ]);
    expect(await requestsAfter("ticket.evidence_changed", { ticket_id: "t-9", project_id: "p-2", cause: "report" })).toEqual([]);
    const run = { trail_id: "tr-lane", play_id: "pl-1", target_type: "ticket", target_id: "t-1", state: "waiting", activity: null, ended_at: null, last_error: "", project_id: "p-1", workspace_id: "ws-2" };
    expect(await requestsAfter("play.run", run)).toEqual(["/api/tickets/lanes?project_id=p-1&lane=needs_you&limit=100"]);
    expect((await requestsAfter("ticket.deleted", { id: "t-8", title: "Eighth", project_id: "p-1" })).sort()).toEqual([
      "/api/tickets/lanes?project_id=p-1&lane=needs_you&limit=100",
      "/api/tickets/lanes?workspace_id=ws-1&lane=working&limit=5",
    ]);
    const status = { id: "st-1", project_id: "p-1", name: "Shipped", position: 0, kind: "done", icon: "", created_at: "", updated_at: "" };
    const merge = { ticket_id: "t-8", into_id: "t-7", project_id: "p-1", actor: {} };
    for (const [topic, frame] of [["ticket.merged", merge], ["ticket.unmerged", merge], ["status.updated", { status, previous_kind: "progress" }], ["status.deleted", { status }]] as const) {
      expect((await requestsAfter(topic, frame)).sort(), topic).toEqual([
        "/api/tickets/lanes?project_id=p-1&lane=needs_you&limit=100",
        "/api/tickets/lanes?workspace_id=ws-1&lane=working&limit=5",
      ]);
    }
    expect(await requestsAfter("status.updated", { status, previous_kind: "done" }), "a renamed column moves no ticket").toEqual([]);
  });

  it("shows a pull request or branch linked to the ticket that is open, and reads nothing for another cause", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketLinks("t-9");
        useFetchTicketLinks("t-8");
      }),
      respond,
    );
    expect(await requestsAfter("ticket.evidence_changed", { ticket_id: "t-9", project_id: "p-2", cause: "link" })).toEqual(["/api/tickets/t-9/links"]);
    expect(await requestsAfter("ticket.evidence_changed", { ticket_id: "t-9", project_id: "p-2", cause: "checks" })).toEqual([]);
  });

  it("refetches only the frame's stack's jobs and runs when a job's run starts or ends", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchStackJobs("s-1");
        useFetchStackJobRuns("s-1");
        useFetchStackJobs("s-2");
      }),
      (url) => (url.endsWith("/job-runs") ? { items: [], total: 0, has_more: false } : url.endsWith("/jobs") ? [] : respond(url)),
    );
    const place = { workspace_id: "ws-1", project_id: "p-1", stack_id: "s-1" };
    const reads = ["/api/stacks/s-1/job-runs?limit=25&offset=0", "/api/stacks/s-1/jobs"];
    expect((await requestsAfter("stack.jobs_changed", place)).sort()).toEqual(reads);
    expect((await requestsAfter("stack.job_failed", { ...place, run_id: "r-1" })).sort()).toEqual(reads);
    expect((await requestsAfter("runner.disconnected", { runner_id: "rn-1" })).filter((r) => r.endsWith("/jobs")).sort(), "the jobs say no runner is connected").toEqual(["/api/stacks/s-1/jobs", "/api/stacks/s-2/jobs"]);
  });

  it("refetches a copy and its base stack, and no other, when the copy falls asleep", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchStack("s-1");
        useFetchStack("s-1-x");
        useFetchStack("s-2");
      }),
      respond,
    );
    const slept = { workspace_id: "ws-1", project_id: "p-1", stack_id: "s-1-x", stack_name: "api-x", base_stack_id: "s-1", branch: "feature/x" };
    expect((await requestsAfter("stack.slept", slept)).sort()).toEqual(["/api/stacks/s-1", "/api/stacks/s-1-x"]);
  });

  it("refetches an open stack when a runner connects, which its health depends on", async () => {
    const { requestsAfter } = await mountLive(view(() => void useFetchStack("s-1")), respond);
    expect(await requestsAfter("runner.connected", { runner_id: "rn-1" })).toContain("/api/stacks/s-1");
  });

  it("refetches only its workspace's memory list once an interview run finishes", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMemories("ws-1");
        useFetchMemories("ws-2");
      }),
      respond,
    );
    const run = { trail_id: "tr-1", play_id: "pl-1", target_type: "interview", target_id: "p-1", state: "done", activity: null, ended_at: null, last_error: "", project_id: "p-1", workspace_id: "ws-1" };
    expect(await requestsAfter("play.run", run)).toEqual(["/api/memories?workspace_id=ws-1"]);
  });

  it("refetches only the people of the projects a membership change names", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchProjectPeople("p-1");
        useFetchProjectPeople("p-2");
      }),
      respond,
    );
    expect(await requestsAfter("workspace.member.updated", { user_id: "u-2", workspace_id: "ws-1", project_ids: ["p-1"] })).toEqual([
      "/api/projects/p-1/people",
    ]);
  });

  it("renames a category without a request", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchCategories();
        useFetchProjectCategories("p-1");
      }),
      respond,
    );
    const category = { id: "cat-1", project_id: "p-1", name: "Billing", position: 0, color: "", created_at: "", updated_at: "" };
    expect(await requestsAfter("category.updated", { category })).toEqual([]);
  });

  it("refetches the people and team, not the viewer's own account, when someone else renames themselves", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchWorkspacePeople("ws-1");
        useFetchTeam();
      }),
      respond,
    );
    expect((await requestsAfter("account.profile_updated", { account_id: "u-2" })).sort()).toEqual(["/api/team", "/api/workspaces/ws-1/people"]);
  });

  it("refetches only the team when someone joins another workspace", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchWorkspaces();
        useFetchWorkspacePeople("ws-1");
        useFetchTeam();
      }),
      respond,
    );
    expect(await requestsAfter("workspace.member.added", { user_id: "u-3", workspace_id: "ws-2" })).toEqual(["/api/team"]);
  });

  it("rereads an open project's repositories when somebody else changes them", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchProject("p-1");
        useFetchProjectRepos("p-1");
        useFetchProjectRepos("p-2");
      }),
      respond,
    );
    const updated = { project_id: "p-1", workspace_id: "ws-1", name: "Core", icon: "", prefix: "CORE", updated_at: "", repositories: true };
    expect((await requestsAfter("project.updated", updated)).sort()).toEqual(["/api/projects/p-1", "/api/projects/p-1/repos"]);
  });

  it("shows a label, and a project's new name, without a request, and rereads the categories of a reordered project", async () => {
    const { client, requestsAfter } = await mountLive(
      view(() => {
        useFetchTicketsByProject("p-1");
        useFetchWorkspaceProjects("ws-1");
        useFetchProjectCategories("p-1");
        useFetchProjectCategories("p-2");
      }),
      (url) => (url === "/api/projects" ? [{ id: "p-1", name: "Core", icon: "", workspace_id: "ws-1" }] : respond(url)),
    );
    const labelled = { id: "t-1", project_id: "p-1", doc_id: "", category_id: "cat-1", status: "st-1", position: 0, title: "Login", updated_at: "", labels: ["bug"] };
    expect(await requestsAfter("ticket.labels_changed", { ticket: labelled, added: ["bug"], removed: [] })).toEqual([]);
    expect(client.getQueryData(["getTicketsByProject", "p-1"])).toEqual([labelled]);
    expect(await requestsAfter("project.updated", { project_id: "p-1", workspace_id: "ws-1", name: "Platform", icon: "globe", updated_at: "" })).toEqual([]);
    expect(client.getQueryData(["getProjects", "ws-1"])).toMatchObject([{ id: "p-1", name: "Platform", icon: "globe" }]);
    expect(await requestsAfter("category.reordered", { project_id: "p-1", category_ids: ["cat-1"] })).toEqual(["/api/categories?project_id=p-1"]);
  });

  it.each([
    ["project.created", { project_id: "p-9", workspace_id: "ws-1", name: "Web", prefix: "WEB", icon: "" }, ["/api/projects?workspace_id=ws-1"]],
    ["project.reordered", { workspace_id: "ws-1" }, ["/api/projects?workspace_id=ws-1"]],
    ["project.deleted", { workspace_id: "ws-1" }, ["/api/projects/p-1", "/api/projects?workspace_id=ws-1"]],
  ])("rereads one workspace's projects on %s, and an open project only when one was deleted", async (topic, payload, requests) => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchWorkspaceProjects("ws-1");
        useFetchWorkspaceProjects("ws-2");
        useFetchProject("p-1");
        useFetchProject("p-2");
      }),
      (url) => ({ "/api/projects/p-1": { id: "p-1", workspace_id: "ws-1" }, "/api/projects/p-2": { id: "p-2", workspace_id: "ws-2" } })[url] ?? respond(url),
    );
    expect((await requestsAfter(topic, payload)).sort()).toEqual(requests);
  });

  it.each([
    ["status.reordered", { project_id: "p-1", status_ids: [] }, ["/api/statuses?project_id=p-1"]],
    ["ticket_type.reordered", { project_id: "p-1", ticket_type_ids: [] }, ["/api/ticket-types?project_id=p-1"]],
    ["ticket_view.changed", { view_id: "v-1", project_id: "p-1", owner_id: "u-me", shared: false }, ["/api/ticket-views?project_id=p-1"]],
    ["category.deleted", { category: { id: "cat-1", project_id: "p-1" } }, ["/api/tickets?project_id=p-1&without=body"]],
  ])("rereads only what %s names, and nothing of another project", async (topic, payload, requests) => {
    const { client, requestsAfter } = await mountLive(
      view(() => {
        useBoardReads("p-1");
        useBoardReads("p-2");
      }),
      (url, params) => (params?.project_id === "p-2" ? [] : respond(url)),
    );
    expect(await requestsAfter(topic, payload)).toEqual(requests);
    expect(client.getQueryData(["getProjectCategories", "p-1"])).toHaveLength(topic === "category.deleted" ? 0 : 1);
  });

  // The calendar, a duplicate's links, what shipped, and a project's counts, each showing a ticket that changes elsewhere.
  const shown = { id: "t-1", project_id: "p-1", title: "Login", status: "st-1", due_on: "2026-10-05", updated_at: "2026-10-01T10:00:00Z" };
  const linkSet = { found_in: null, origin_unknown: false, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children: [] };
  const showingTickets: Record<string, unknown> = {
    "/api/tickets/due": { items: [shown] },
    "/api/tickets/t-7/ticket-links": { ...linkSet, merged_into: { id: "t-1", title: "Login", status: "st-1", finished: false } },
    "/api/projects/p-1/shipped": { tickets: [{ id: "t-1", title: "Login" }], deploys: [] },
    "/api/projects/p-2/shipped": { tickets: [], deploys: [] },
  };
  const renamed = { ...shown, title: "Login hangs", updated_at: "2026-10-01T10:00:05Z" };

  it.each([
    ["ticket.updated", { ticket: { ...shown, body: "more", updated_at: "2026-10-01T10:00:05Z" } }, []],
    ["ticket.updated", { ticket: renamed }, ["/api/projects/p-1/shipped", "/api/tickets/t-7/ticket-links"]],
    ["ticket.status_changed", { ticket: { ...shown, status: "st-2", updated_at: "2026-10-01T10:00:05Z" } }, ["/api/projects/p-1/shipped", "/api/tickets/t-7/ticket-links"]],
    ["ticket.deleted", { id: "t-1", project_id: "p-1" }, ["/api/projects/p-1/shipped", "/api/tickets/due", "/api/tickets/t-7/ticket-links"]],
  ])("keeps the calendar, a duplicate's links and what shipped in step on %s", async (topic, payload, paths) => {
    const { client, requestsAfter } = await mountLive(
      view(() => {
        useFetchDueTickets("ws-1", "2026-10-01", "2026-10-31");
        useFetchTicketLinkSet("t-7");
        useFetchShipped("p-1");
        useFetchShipped("p-2");
      }),
      (url) => showingTickets[url] ?? respond(url),
    );
    const requests = await requestsAfter(topic, payload);
    expect(requests.map((request) => request.split("?")[0]).filter((path) => path !== "/api/tickets/t-1").sort()).toEqual(paths);
    const due = client.getQueryData<{ title: string; status: string }[]>(["getDueTickets", "ws-1", "2026-10-01", "2026-10-31"]);
    if ("ticket" in payload) expect(due).toEqual([payload.ticket]);
  });

  it.each(["ticket.merged", "ticket.unmerged"])("rereads a project's ticket counts and thread marks on %s", async (topic) => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchProjectTicketCounts("ws-1");
        useFetchChatThreadIndicators("p-1");
      }),
      () => ({}),
    );
    expect(await requestsAfter(topic, { ticket_id: "t-1", into_id: "t-2", project_id: "p-1" })).toHaveLength(2);
  });

  it("refetches only the viewer's instance permissions when a role changes in another workspace", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchMyRole("ws-1");
        useFetchWorkspaceRoles("ws-1");
      }),
      respond,
    );
    expect(await requestsAfter("role.updated", { role_id: "r-9", workspace_id: "ws-2" })).toEqual(["/api/auth/me"]);
  });

  it("rereads the viewer's own role alone when it is renamed, and every open read once it gives them less", async () => {
    let mine = { role_name: "Client", roles: [{ id: "r-9", name: "Client", is_owner: false }], permissions: ["docs:read", "tickets:read"] };
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchMyRole("ws-1");
        useFetchStack("s-1");
      }),
      (url) => (url === "/api/workspaces/ws-1/me" ? mine : respond(url)),
    );
    const frame = { role_id: "r-9", workspace_id: "ws-1" };
    mine = { ...mine, role_name: "Guest", roles: [{ id: "r-9", name: "Guest", is_owner: false }] };
    expect((await requestsAfter("role.updated", frame)).sort()).toEqual(["/api/auth/me", "/api/workspaces/ws-1/me"]);
    mine = { ...mine, permissions: ["docs:read"] };
    expect(await requestsAfter("role.updated", frame)).toContain("/api/stacks/s-1");
  });

  it("refetches only the viewer's own permissions when a rule for one of their roles changes", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchMyRole("ws-1");
        useFetchWorkspaceRoles("ws-1");
      }),
      respond,
    );
    const frame = { resource_type: "doc", resource_id: "d-1", target: "role", user_id: "", role_id: "r-9" };
    expect((await requestsAfter("access.grant.changed", frame)).sort()).toEqual(["/api/auth/me", "/api/workspaces/ws-1/me"]);
  });

  it("refetches the viewer's own permissions when an Owner saves the Access page, so their projects arrive without a reload", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useFetchMe();
        useFetchMyRole("ws-1");
        useFetchWorkspaceRoles("ws-1");
      }),
      respond,
    );
    const frame = { resource_type: "workspace", resource_id: "ws-1", target: "role", user_id: "" };
    expect((await requestsAfter("access.grant.changed", frame)).sort()).toEqual(["/api/auth/me", "/api/workspaces/ws-1/me"]);
  });

  it("rereads only the changed doc's answers when a rule on it moves", async () => {
    const { requestsAfter } = await mountLive(
      view(() => {
        useEntityActions("doc", "d-1");
        useEntityActions("doc", "d-2");
      }),
      respond,
    );
    const frame = { resource_type: "doc", resource_id: "d-1", target: "role", user_id: "", role_id: "r-9" };
    expect(await requestsAfter("access.grant.changed", frame)).toEqual(["/api/permissions/explain?resource_type=doc&resource_id=d-1"]);
  });

  it("rereads the open doc's answers when a rule on its folder moves, since the frame names no doc", async () => {
    const { requestsAfter } = await mountLive(view(() => useEntityActions("doc", "d-1")), respond);
    const frame = { resource_type: "folder", resource_id: "f-1", target: "role", user_id: "", role_id: "r-9" };
    expect(await requestsAfter("access.grant.changed", frame)).toEqual(["/api/permissions/explain?resource_type=doc&resource_id=d-1"]);
  });

  it("sends nothing when another computer's setup turn moves", async () => {
    const { requestsAfter } = await mountLive(view(() => useFetchComputerSetup("c-1")), respond);
    expect(await requestsAfter("computer.setup_turn_changed", { computer_id: "c-2", user_id: "u-me", state: "running" })).toEqual([]);
  });

  it("sends nothing when a bot changes in another conversation", async () => {
    const { requestsAfter } = await mountLive(view(() => useFetchBotwebhooks("c-1")), respond);
    expect(await requestsAfter("botwebhook.updated", { botwebhook_id: "b-9", conversation_id: "c-2", workspace_id: "ws-1", name: "ci" })).toEqual([]);
  });

  it("sends nothing when another project's interview sources change", async () => {
    const { requestsAfter } = await mountLive(view(() => useFetchInterviewSources("p-1")), respond);
    expect(await requestsAfter("interview_source.changed", { workspace_id: "ws-1", project_id: "p-2", source_id: "src-9" })).toEqual([]);
  });
});

describe("requests a return to the tab sends", () => {
  afterEach(() => {
    vi.useRealTimers();
    queryClient.clear();
  });

  it("refetches only the repository search, since the socket already pushes every other change", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    vi.mocked(api.get).mockReset();
    vi.mocked(api.get).mockImplementation(async (url: string) => ({ data: url === "/api/repositories" ? { repositories: [] } : respond(url) }));
    render(
      <QueryClientProvider client={queryClient}>
        <MemoryRouter>
          {view(() => {
            useFetchConversations("ws-1");
            useFetchChatUnread("ws-1");
            useFetchTicketsByProject("p-1");
            useFetchDocs();
            useFetchMe();
            useSearchRepositories("acme");
          })}
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await vi.waitFor(() => expect(queryClient.isFetching()).toBe(0));
    vi.mocked(api.get).mockClear();

    vi.useFakeTimers({ toFake: ["Date"], now: Date.now() + 60_000 });
    act(() => focusManager.setFocused(false));
    act(() => focusManager.setFocused(true));
    await vi.waitFor(() => expect(vi.mocked(api.get)).toHaveBeenCalled());
    await vi.waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(vi.mocked(api.get).mock.calls.map(([url]) => url)).toEqual(["/api/repositories"]);
  });
});
