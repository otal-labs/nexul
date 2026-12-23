import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { useBoardFilters } from "@/hooks/useBoardFilters";
import { useBoardFilterStore } from "@/stores/boardFilterStore";
import type { Ticket, TicketStatus } from "@/models/Ticket";
import { makeTicket } from "@/test/makeTicket";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn() },
  errorMessage: vi.fn(),
}));

const ticket = (id: string, projectId: string, overrides: Partial<Ticket> = {}): Ticket => makeTicket({
  id,
  project_id: projectId,
  title: "t",
  status: "open",
  reporter: { kind: "user", login: "oscar97" },
  ...overrides,
});

const wrapperAt = (path: string) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <MemoryRouter initialEntries={[path]}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </MemoryRouter>
  );
};
const wrapper = ({ children }: { children: ReactNode }) => (
  <MemoryRouter>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{children}</QueryClientProvider>
  </MemoryRouter>
);

beforeEach(() => {
  useBoardFilterStore.setState({ picked: {} });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: "u-lena", login: "lena" } } };
    if (url === "/api/statuses") {
      return {
        data: [
          { id: "open", name: "Open", kind: "backlog", icon: "Circle", position: 0 },
          { id: "qa", name: "QA", kind: "testing", icon: "Circle", position: 1 },
        ],
      };
    }
    return { data: [] };
  });
});

describe("useBoardFilters", () => {
  it("keeps the filters through a ticket and back, for their own project only, until Clear all", async () => {
    const tickets = [ticket("t-1", "p-1", { title: "Checkout" }), ticket("t-2", "p-1"), ticket("t-3", "p-2")];
    const board = renderHook(({ project }) => useBoardFilters(tickets, project), { wrapper, initialProps: { project: "p-1" } });
    act(() => board.result.current.setSearch("check"));
    act(() => board.result.current.toggleStatus("open"));
    expect(board.result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1"]);

    board.rerender({ project: "p-2" });
    expect(board.result.current.filteredTickets.map((t) => t.id)).toEqual(["t-3"]);
    board.unmount();

    const back = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    expect(back.result.current.filters).toMatchObject({ search: "check", statusIds: ["open"] });
    expect(back.result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1"]);
    act(() => back.result.current.clearAll());
    expect(back.result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1", "t-2"]);
  });

  it("a view named by the URL sets the filters until they are edited, counts its tickets, and Clear all closes it", async () => {
    const base = vi.mocked(api.get).getMockImplementation();
    const payments = { id: "v-1", name: "Payments", mine: true, can_edit: true, filter: { category_id: null, status_ids: ["open"], labels: ["payments"], type_id: "", developers: [], unblocked: false, search: "" } };
    vi.mocked(api.get).mockImplementation(async (url: string) => (url === "/api/ticket-views" ? { data: [payments] } : base?.(url)));
    const tickets = [
      ticket("t-1", "p-1", { labels: ["payments"] }),
      ticket("t-2", "p-1", { labels: ["payments"], status: "qa" as TicketStatus }),
      ticket("t-3", "p-1"),
    ];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper: wrapperAt("/board/p-1?view=v-1") });

    await waitFor(() => expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1"]));
    expect(result.current.views.counts).toEqual({ "v-1": 1 });
    expect(result.current.views.edited).toBe(false);

    act(() => result.current.toggleStatus("qa"));
    expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1", "t-2"]);
    expect(result.current.views.edited).toBe(true);
    expect(result.current.views.current.status_ids).toEqual(["open", "qa"]);

    act(() => result.current.clearAll());
    expect(result.current.views.active).toBeUndefined();
    expect(result.current.filteredTickets).toHaveLength(3);
  });

  it("shows all tickets when no project is locked", () => {
    const tickets = [ticket("t-1", "p-1"), ticket("t-2", "p-2")];
    const { result } = renderHook(() => useBoardFilters(tickets), { wrapper });
    expect(result.current.filteredTickets).toHaveLength(2);
    expect(result.current.filters.projectIds).toEqual([]);
  });

  it("scopes tickets and developers to a single project when a projectId is locked", () => {
    const tickets = [ticket("t-1", "p-1", { developer: "lena" }), ticket("t-2", "p-2", { developer: "bob" })];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1"]);
    expect(result.current.filters.projectIds).toEqual(["p-1"]);
    expect(result.current.developers).toEqual([{ key: "lena", login: "lena" }]);
  });

  it("narrows to the picked developers, one per person however their login was spelled", () => {
    const tickets = [
      ticket("t-1", "p-1", { developer: "oscar97", developer_id: "u-oscar" }),
      ticket("t-2", "p-1", { developer: "bob" }),
      ticket("t-3", "p-1", { developer: "Oscar97", developer_id: "u-oscar" }),
    ];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    expect(result.current.developers).toEqual([{ key: "bob", login: "bob" }, { key: "u-oscar", login: "Oscar97" }]);
    act(() => result.current.toggleDeveloper("bob"));
    expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["t-2"]);
    act(() => result.current.toggleDeveloper("bob"));
    act(() => result.current.toggleDeveloper("u-oscar"));
    expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["t-1", "t-3"]);
  });

  it("waiting for me to test keeps only my tickets in testing-stage columns", async () => {
    const tickets = [
      ticket("mine-testing", "p-1", { tester: "Lena", tester_id: "u-lena", status: "qa" as TicketStatus }),
      ticket("mine-backlog", "p-1", { tester: "lena", tester_id: "u-lena", status: "open" as TicketStatus }),
      ticket("theirs-testing", "p-1", { tester: "bob", status: "qa" as TicketStatus }),
    ];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    await waitFor(() => expect(result.current.showWaitingForMeToTest).toBe(true));

    act(() => result.current.toggleWaitingForMeToTest());
    await waitFor(() => expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["mine-testing"]));

    act(() => result.current.clearAll());
    expect(result.current.filters.waitingForMeToTest).toBe(false);
    expect(result.current.filteredTickets).toHaveLength(3);
  });

  it("does not offer the toggle when I test nothing on this board", async () => {
    const tickets = [ticket("t-1", "p-1", { tester: "bob", status: "qa" as TicketStatus })];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/auth/me"));
    expect(result.current.showWaitingForMeToTest).toBe(false);
  });

  it("playing keeps the tickets with a run going or waiting on an answer, and is offered only while one is", async () => {
    const base = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/plays/runs/active") return { data: { active: { running: "tr-1", asking: "tr-2" }, waiting: { asking: "tr-2" } } };
      return base?.(url);
    });
    const tickets = [ticket("running", "p-1"), ticket("asking", "p-1"), ticket("idle", "p-1")];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    expect(result.current.showPlaying).toBe(false);
    await waitFor(() => expect(result.current.showPlaying).toBe(true));

    act(() => result.current.togglePlaying());
    expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["running", "asking"]);

    act(() => result.current.clearAll());
    expect(result.current.filteredTickets).toHaveLength(3);
  });

  it("needs answer keeps only the tickets whose run is stopped on a question", async () => {
    const base = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/plays/runs/active") return { data: { active: { running: "tr-1", asking: "tr-2" }, waiting: { asking: "tr-2" } } };
      return base?.(url);
    });
    const tickets = [ticket("running", "p-1"), ticket("asking", "p-1"), ticket("idle", "p-1")];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });

    act(() => result.current.toggleNeedsAnswer());
    await waitFor(() => expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["asking"]));

    act(() => result.current.toggleNeedsAnswer());
    expect(result.current.filteredTickets).toHaveLength(3);
  });

  it("not blocked hides the tickets still waiting on a blocker", async () => {
    const base = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/tickets/blockers") return { data: { waiting: [{ id: "free" }], cleared: [] } };
      return base?.(url);
    });
    const tickets = [ticket("waiting", "p-1"), ticket("cleared", "p-1"), ticket("free", "p-1")];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });

    act(() => result.current.toggleUnblocked());
    await waitFor(() => expect(result.current.filteredTickets.map((t) => t.id)).toEqual(["cleared", "free"]));

    act(() => result.current.toggleUnblocked());
    expect(result.current.filteredTickets).toHaveLength(3);
  });

  it("priority keeps the tickets at any picked priority, none and an unset field included, and a view saves it highest first", () => {
    const tickets = [ticket("urgent", "p-1", { priority: "urgent" }), ticket("low", "p-1", { priority: "low" }), ticket("unset", "p-1")];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    const ids = () => result.current.filteredTickets.map((t) => t.id);

    act(() => result.current.togglePriority(""));
    expect(ids()).toEqual(["unset"]);
    act(() => result.current.togglePriority("urgent"));
    expect(ids()).toEqual(["urgent", "unset"]);
    expect(result.current.views.current.priorities).toEqual(["urgent", ""]);
    expect(result.current.views.savable).toBe(true);
  });

  it("search matches the title, the bare number, or the full key", () => {
    const tickets = [
      ticket("login", "p-1", { title: "Fix the Login page", number: 12 }),
      ticket("other", "p-1", { title: "Ship logs", number: 3 }),
    ];
    const { result } = renderHook(() => useBoardFilters(tickets, "p-1"), { wrapper });
    const ids = () => result.current.filteredTickets.map((t) => t.id);

    act(() => result.current.setSearch("  login "));
    expect(ids()).toEqual(["login"]);
    act(() => result.current.setSearch("12"));
    expect(ids()).toEqual(["login"]);
    act(() => result.current.setSearch("WEB-3"));
    expect(ids()).toEqual(["other"]);
    act(() => result.current.setSearch(""));
    expect(ids()).toEqual(["login", "other"]);
  });
});
