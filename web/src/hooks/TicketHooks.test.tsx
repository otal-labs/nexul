import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api, errorMessage } from "@/api/client";
import { ticketMoveRequest } from "@/api/ticketMoveRequest";
import {
  useAddLabel,
  useCreateTicket,
  useFetchTicket,
  useFetchTicketIdByKey,
  useFetchTicketsByDoc,
  useFetchTicketsByProject,
  useRemoveLabel,
  useSetTicketDueOn,
  useUpdateTicket,
  useUpdateTicketPosition,
  useUpdateTicketStatus,
  ticketFollower,
} from "@/hooks/TicketHooks";
import { ticketEdited } from "@/hooks/TicketCache";
import { TicketStatus, type Ticket } from "@/models/Ticket";
import { queryClient } from "@/lib/queryClient";
import { dropCard, type Row } from "@nexul/client-core/testing/liveWorld";
import { followFrame, isStale, seeded } from "@/test/followFrame";
vi.mock("@/api/client", () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const ticket = {
  id: "t-1",
  project_id: "p-1",
  title: "Fix storage",
  body: "write migrations",
  status: TicketStatus.Open,
  doc_id: "doc-1",
  developer: "oscar",
  tester: "",
  reporter: { kind: "user", login: "oscar" },
  due_on: "",
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
};

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  vi.mocked(toast.error).mockClear();
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.patch).mockReset();
  vi.mocked(api.delete).mockReset();
});

describe("ticket reads", () => {
  it("loads a project's list without bodies and a single ticket", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [ticket] });
    const list = renderHook(() => useFetchTicketsByProject("p-1"), { wrapper });
    await waitFor(() => expect(list.result.current.data).toEqual([ticket]));
    expect(api.get).toHaveBeenCalledWith("/api/tickets", { params: { project_id: "p-1", without: "body" } });

    vi.mocked(api.get).mockResolvedValue({ data: ticket });
    const one = renderHook(() => useFetchTicket("t-1"), { wrapper });
    await waitFor(() => expect(one.result.current.data).toEqual(ticket));
    expect(api.get).toHaveBeenCalledWith("/api/tickets/t-1");
  });
});

describe("useFetchTicketIdByKey", () => {
  it("reads the one ticket a key names and seeds its view, so the page that opens it by id reads nothing again", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: ticket });
    const client = new QueryClient({ defaultOptions: queryClient.getDefaultOptions() });
    const shared = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    const byKey = renderHook(() => useFetchTicketIdByKey("BE-7", "ws-1"), { wrapper: shared });
    await waitFor(() => expect(byKey.result.current.data).toBe("t-1"));
    const byId = renderHook(() => useFetchTicket("t-1"), { wrapper: shared });

    expect(byId.result.current.data).toEqual(ticket);
    expect(api.get).toHaveBeenCalledTimes(1);
    expect(api.get).toHaveBeenCalledWith("/api/tickets/BE-7", { params: { workspace: "ws-1" } });
  });
});

describe("useFetchTicketsByDoc", () => {
  it("scopes by doc", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [ticket] });
    const { result } = renderHook(() => useFetchTicketsByDoc("doc-1"), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual([ticket]));
    expect(api.get).toHaveBeenCalledWith("/api/tickets", { params: { doc_id: "doc-1" } });
  });
});

describe("useCreateTicket", () => {
  it("posts and refetches the project lists that hold the new ticket", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: ticket });
    const client = seeded([
      [["getTicketsByProject", "p-1"], []],
      [["getTicketsByProject", "p-2"], []],
    ]);
    const { result } = renderHook(() => useCreateTicket(), {
      wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await result.current.mutateAsync({ title: "Fix storage", body: "write migrations", project_id: "p-1", doc_id: "doc-1", developer: "oscar" });
    expect(api.post).toHaveBeenCalledWith("/api/tickets", {
      title: "Fix storage",
      body: "write migrations",
      project_id: "p-1",
      doc_id: "doc-1",
      developer: "oscar",
    });
    expect(isStale(client, ["getTicketsByProject", "p-1"])).toBe(true);
    expect(isStale(client, ["getTicketsByProject", "p-2"])).toBe(false);
  });
});

describe("ticket write failures", () => {
  it("toasts a refused create and a refused move", async () => {
    vi.mocked(api.post).mockRejectedValue(new Error("boom"));
    vi.mocked(api.patch).mockRejectedValue(new Error("boom"));
    const create = renderHook(() => useCreateTicket(), { wrapper });
    await create.result.current.mutateAsync({ title: "x", body: "", project_id: "p-1" }).catch(() => {});
    await waitFor(() => expect(toast.error).toHaveBeenCalledTimes(1));

    const move = renderHook(() => useUpdateTicketPosition(), { wrapper });
    await move.result.current.mutateAsync({ id: "t-1", after: "t-2" }).catch(() => {});
    await waitFor(() => expect(toast.error).toHaveBeenCalledTimes(2));
  });
});

describe("useUpdateTicket", () => {
  it("patches the title and body", async () => {
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticket, title: "New title", body: "New body" } });
    const { result } = renderHook(() => useUpdateTicket(), { wrapper });
    await result.current.mutateAsync({ id: "t-1", title: "New title", body: "New body" });
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1", { title: "New title", body: "New body" });
  });

  it("surfaces the error toast on failure", async () => {
    vi.mocked(api.patch).mockRejectedValue(new Error("boom"));
    vi.mocked(errorMessage).mockReturnValue("boom");
    const { result } = renderHook(() => useUpdateTicket(), { wrapper });
    await expect(
      result.current.mutateAsync({ id: "t-1", title: "New title", body: "" }),
    ).rejects.toThrow();
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("boom"));
  });
});

// Each edit hands the server's ticket to the cache, so every view shows it without a refetch.
type Wrapper = ({ children }: { children: ReactNode }) => ReactNode;
describe.each([
  ["useUpdateTicket", async (w: Wrapper) => renderHook(() => useUpdateTicket(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", title: "New title", body: "" })],
  ["useUpdateTicketStatus", async (w: Wrapper) => renderHook(() => useUpdateTicketStatus(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", status: TicketStatus.Done })],
  ["useSetTicketDueOn", async (w: Wrapper) => renderHook(() => useSetTicketDueOn(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", dueOn: "2026-10-30" })],
])("%s", (_, save) => {
  it("puts the server's ticket in every cached view", async () => {
    const saved = { ...ticket, title: "New title", status: TicketStatus.Done, updated_at: "2026-08-02T12:00:05Z" };
    vi.mocked(api.patch).mockResolvedValue({ data: saved });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const views = [["getTicketsByDoc", "doc-1"], ["getTicketsByProject", "p-1"]];
    for (const key of views) client.setQueryData(key, [ticket]);
    client.setQueryData(["getTicket", "t-1"], ticket);
    await save(({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>);
    for (const key of views) expect(client.getQueryData(key)).toEqual([saved]);
    expect(client.getQueryData(["getTicket", "t-1"])).toEqual(saved);
  });
});

describe("useUpdateTicketPosition", () => {
  it("names the cards around the slot and gives the answer to the drop, without a success toast", async () => {
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticket, position: 3 } });
    vi.mocked(toast.success).mockClear();
    const { result } = renderHook(() => useUpdateTicketPosition(), { wrapper });
    await expect(result.current.mutateAsync({ id: "t-1", after: "t-2", before: "t-3" })).resolves.toMatchObject({ position: 3 });
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/position", { after_id: "t-2", before_id: "t-3" }, ticketMoveRequest);
    expect(toast.success).not.toHaveBeenCalled();
  });
});

describe("the ticket follower", () => {
  it("puts a ticket whose due date changed into the views holding it, without a request", async () => {
    const client = seeded([
      [["getTicketsByProject", "p-1"], [ticket]],
      [["getTicket", "t-1"], ticket],
    ]);
    await followFrame(ticketFollower, "ticket.due_date_changed", { ticket: { ...ticket, due_on: "2026-10-30" }, previous_due_on: "" }, client);
    expect(client.getQueryData<Ticket>(["getTicket", "t-1"])?.due_on).toBe("2026-10-30");
    expect(client.getQueryData<Ticket[]>(["getTicketsByProject", "p-1"])?.[0]?.due_on).toBe("2026-10-30");
  });

  const inColumn = (id: string, status: string) => ({ id, project_id: "p-1", doc_id: "", status, title: id, updated_at: "" });

  it("refetches the tickets of a deleted column and the lists holding them, and leaves other lists alone", async () => {
    const client = seeded([
      [["getTicketsByProject", "p-1"], [inColumn("t-1", "st-gone"), inColumn("t-2", "st-kept")]],
      [["getTicketsByProject", "p-2"], [{ ...inColumn("t-3", "st-other"), project_id: "p-2" }]],
      [["getTicket", "t-1"], inColumn("t-1", "st-gone")],
      [["getTicket", "t-2"], inColumn("t-2", "st-kept")],
    ]);
    await followFrame(ticketFollower, "status.deleted", { status: { id: "st-gone", project_id: "p-1" } }, client);
    expect([["getTicketsByProject", "p-1"], ["getTicket", "t-1"]].map((key) => isStale(client, key))).toEqual([true, true]);
    expect([["getTicketsByProject", "p-2"], ["getTicket", "t-2"]].map((key) => isStale(client, key))).toEqual([false, false]);
  });

  describe("a ticket moved to another category", () => {
    const card = (id: string, category_id: string, position: number, revision = 4) =>
      ({ ...inColumn(id, "st-1"), category_id, position, revision, updated_at: "2026-10-01T10:00:00Z" }) as Row;
    const board = [card("t-1", "cat-a", 0), card("t-2", "cat-b", 0), card("t-3", "cat-b", 1)];
    const key = ["getTicketsByProject", "p-1"];
    const frame = { ticket_id: "t-1", category_id: "cat-b", project_id: "p-1", position: 2, revision: 5, updated_at: "2026-10-01T10:00:09Z" };
    const inLane = { ...card("t-1", "cat-b", 2, 5), updated_at: frame.updated_at };

    it("stands where the server put it and is dragged on from there, without a request", async () => {
      const client = seeded([[key, board], [["getTicket", "t-1"], board[0]]]);
      await followFrame(ticketFollower, "ticket.category_changed", frame, client);
      expect(client.getQueryData(key)).toEqual([inLane, ...board.slice(1)]);
      expect(client.getQueryData(["getTicket", "t-1"])).toEqual(inLane);
      const { rows, move } = dropCard([inLane, ...board.slice(1)], inLane, { after_id: "t-2" }, "2026-10-01T10:00:19Z");
      await followFrame(ticketFollower, "ticket.position_changed", move, client);
      expect(client.getQueryData(key)).toEqual(rows);
      expect([key, ["getTicket", "t-1"]].map((view) => isStale(client, view))).toEqual([false, false]);
    });

    it("still follows its next change when the board had read the move before the frame came", async () => {
      const client = seeded([[key, [card("t-1", "cat-c", 0, 6)]]]);
      await followFrame(ticketFollower, "ticket.category_changed", frame, client);
      expect(client.getQueryData(key)).toEqual([card("t-1", "cat-c", 0, 6)]);
      const finished = { ...card("t-1", "cat-c", 0, 7), status: "st-2" };
      await followFrame(ticketFollower, "ticket.status_changed", { ticket: finished }, client);
      expect(client.getQueryData(key)).toEqual([finished]);
    });

    it("keeps the title the board shows when a page opened earlier missed the rename, and that page is read", async () => {
      const client = seeded([[key, [{ ...card("t-1", "cat-a", 0), title: "Renamed" }]], [["getTicket", "t-1"], card("t-1", "cat-a", 0, 3)]]);
      await followFrame(ticketFollower, "ticket.category_changed", frame, client);
      expect(client.getQueryData(key)).toEqual([{ ...inLane, title: "Renamed" }]);
      expect([key, ["getTicket", "t-1"]].map((view) => isStale(client, view))).toEqual([false, true]);
    });

    it("keeps the columns the viewer just moved it to on screen, and is read once the last of them is saved", async () => {
      const client = seeded([[key, board]]);
      const shown = () => client.getQueryData<Row[]>(key)?.[0]?.status;
      const first = await ticketEdited(client, "t-1", () => ({ status: "st-2" }));
      await followFrame(ticketFollower, "ticket.category_changed", frame, client);
      const second = await ticketEdited(client, "t-1", () => ({ status: "st-3" }));
      expect([shown(), isStale(client, key)]).toEqual(["st-3", false]);
      await first.saved({ ...inLane, status: "st-2", revision: 6 } as unknown as Ticket);
      expect([shown(), isStale(client, key)]).toEqual(["st-3", false]);
      await second.saved({ ...inLane, status: "st-3", revision: 7 } as unknown as Ticket);
      expect([shown(), isStale(client, key)]).toEqual(["st-3", true]);
    });

    it("has its row on the home page read when nothing else holds it", async () => {
      const rows = ["getTicketRows", "p-1", ["t-1"]];
      const client = seeded([[rows, [board[0]]]]);
      await followFrame(ticketFollower, "ticket.category_changed", frame, client);
      expect(isStale(client, rows)).toBe(true);
    });

    it("is read when an older server names no place", async () => {
      const client = seeded([[key, board]]);
      await followFrame(ticketFollower, "ticket.category_changed", { ticket_id: "t-1", category_id: "cat-b", project_id: "p-1" }, client);
      expect(isStale(client, key)).toBe(true);
    });
  });

  it("refetches a ticket and its branches once its run ends, and nothing for a run still going or on a doc", async () => {
    const client = seeded([
      [["getTicketsByProject", "p-1"], [inColumn("t-9", "st-1")]],
      [["getTicket", "t-9"], inColumn("t-9", "st-1")],
      [["getTicketLinks", "t-9"], { prs: [], branches: [] }],
    ]);
    const run = { trail_id: "tr-1", play_id: "pl-1", target_type: "ticket", target_id: "t-9", activity: null, ended_at: null, last_error: "" };
    await followFrame(ticketFollower, "play.run", { ...run, state: "running" }, client);
    await followFrame(ticketFollower, "play.run", { ...run, target_type: "doc", state: "done" }, client);
    expect(isStale(client, ["getTicket", "t-9"])).toBe(false);

    await followFrame(ticketFollower, "play.run", { ...run, state: "done" }, client);
    expect([["getTicketsByProject", "p-1"], ["getTicket", "t-9"], ["getTicketLinks", "t-9"]].map((key) => isStale(client, key))).toEqual([true, true, true]);
  });
});

describe("ticket field edits", () => {
  const seededClient = (shown: Ticket) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(["getTicketsByProject", "p-1"], [shown]);
    client.setQueryData(["getTicket", "t-1"], shown);
    return client;
  };
  const shownIn = (client: QueryClient) => [client.getQueryData<Ticket[]>(["getTicketsByProject", "p-1"])?.[0], client.getQueryData<Ticket>(["getTicket", "t-1"])];
  const labelled = { ...ticket, labels: ["bug"] } as unknown as Ticket;
  const within = (client: QueryClient): Wrapper => ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  const edits: [string, (w: Wrapper) => Promise<unknown>, Partial<Ticket>][] = [
    ["status", (w) => renderHook(() => useUpdateTicketStatus(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", status: TicketStatus.Done }), { status: TicketStatus.Done }],
    ["an added label", (w) => renderHook(() => useAddLabel(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", label: "ui" }), { labels: ["bug", "ui"] }],
    ["a removed label", (w) => renderHook(() => useRemoveLabel(), { wrapper: w }).result.current.mutateAsync({ id: "t-1", label: "bug" }), { labels: [] }],
  ];

  it.each(edits)("shows %s in every view before the server answers, without a success toast", async (_, save, shows) => {
    let answer: (value: unknown) => void = () => {};
    const sent = new Promise((resolve) => { answer = resolve; });
    vi.mocked(api.patch).mockReturnValue(sent as never);
    vi.mocked(api.post).mockReturnValue(sent as never);
    vi.mocked(api.delete).mockReturnValue(sent as never);
    vi.mocked(toast.success).mockClear();
    const client = seededClient(labelled);
    const saving = save(within(client));
    await waitFor(() => expect(shownIn(client)).toEqual([{ ...labelled, ...shows }, { ...labelled, ...shows }]));
    answer({ data: { ...labelled, ...shows, updated_at: "2026-08-02T12:00:05Z" } });
    await saving;
    expect(toast.success).not.toHaveBeenCalled();
  });

  it.each(edits)("puts %s back when the server refuses it and offers to send it again", async (_, save) => {
    vi.mocked(api.patch).mockRejectedValue(new Error("boom"));
    vi.mocked(api.post).mockRejectedValue(new Error("boom"));
    vi.mocked(api.delete).mockRejectedValue(new Error("boom"));
    vi.mocked(errorMessage).mockReturnValue("boom");
    const client = seededClient(labelled);
    await save(within(client)).catch(() => {});
    expect(shownIn(client)).toEqual([labelled, labelled]);
    expect(toast.error).toHaveBeenCalledTimes(1);
    const [message, options] = vi.mocked(toast.error).mock.calls[0]!;
    expect(message).toBe("boom");
    const retry = (options as { action: { label: string; onClick: () => void } }).action;
    expect(retry.label).toBe("Retry");
    retry.onClick();
    await waitFor(() => expect(toast.error).toHaveBeenCalledTimes(2));
  });

  it("leaves a board drop's status step to the board, which shows the move and refetches once at the end", async () => {
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticket, status: TicketStatus.Done } });
    const client = seededClient(labelled);
    const { result } = renderHook(() => useUpdateTicketStatus(), { wrapper: within(client) });
    await result.current.mutateAsync({ id: "t-1", status: TicketStatus.Done, silent: true });
    expect(shownIn(client)).toEqual([labelled, labelled]);
  });
});
