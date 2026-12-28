import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ContextAwareConfirmation } from "react-confirm";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { getTicketsByProjectKey } from "@/hooks/TicketCache";
import { getProjectStatusesKey } from "@/hooks/StatusHooks";
import { BoardPage } from "@/pages/BoardPage";
import { useBoardStore } from "@/stores/boardStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { pickOption } from "@/test/pickOption";
import { loadTicketForm } from "@/utils/loadTicketForm";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

// Every card and stage header cell is a sortable, so counting useSortable calls counts their renders.
const sortable = vi.hoisted(() => ({ calls: 0 }));
vi.mock("@dnd-kit/sortable", async () => {
  const actual = await vi.importActual<typeof import("@dnd-kit/sortable")>("@dnd-kit/sortable");
  return {
    ...actual,
    useSortable: (...args: Parameters<typeof actual.useSortable>) => {
      sortable.calls += 1;
      return actual.useSortable(...args);
    },
  };
});

const projects = [
  { id: "p-1", name: "Backend", prefix: "BE", position: 0, created_at: "", updated_at: "" },
  { id: "p-2", name: "Frontend", prefix: "FE", position: 1, created_at: "", updated_at: "" },
];

const categories = [
  { id: "c-1", project_id: "p-1", name: "Sprint 1", position: 0, created_at: "", updated_at: "" },
];

const statuses = [
  { id: "open", name: "Open", position: 0, kind: "progress", icon: "", created_at: "", updated_at: "" },
  { id: "done", name: "Done", position: 1, kind: "done", icon: "", created_at: "", updated_at: "" },
];

const ticketTypes = [
  { id: "ticket-type-task", name: "task", position: 0, created_at: "", updated_at: "" },
];

const ticket = (
  id: string,
  projectId: string,
  title: string,
  status: string,
  categoryId = "",
  developer = "",
) => ({
  id,
  project_id: projectId,
  category_id: categoryId,
  type_id: "ticket-type-task",
  title,
  body: "",
  status,
  position: 0,
  number: 1,
  doc_id: "",
  developer,
  tester: "",
  reporter: { kind: "user", login: "oscar" },
  created_at: "2026-08-02T12:00:00Z",
  updated_at: "2026-08-02T12:00:00Z",
  labels: [],
});

const openFilterPopover = async (user: ReturnType<typeof userEvent.setup>) =>
  user.click(await screen.findByRole("button", { name: /^Filter/ }));

const openCreateMenuItem = async (user: ReturnType<typeof userEvent.setup>, label: "New ticket" | "New category") => {
  await user.click(await screen.findByRole("button", { name: "Create" }));
  await user.click(await screen.findByRole("button", { name: label }));
};

// Every render of the board needs a resolved projectId (ticket 08), so most behavioral tests render the scoped route directly; the unscoped "/acme/board" route is exercised in "BoardPage routing" below.
const renderPage = (initialPath = "/acme/board/p-1") => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <MemoryRouter initialEntries={[initialPath]}>
        <Routes>
          <Route path="/acme/board" element={<BoardPage />} />
          <Route path="/acme/board/:projectId" element={<BoardPage />} />
          <Route path="/acme/wizard/project/project" element={<div>project-wizard</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { ...view, client };
};

// A null ticket list never resolves; a category getter lets a test grow the list between fetches.
const mockGet = (
  tickets: unknown[] | null,
  projectList: typeof projects = projects,
  categoryList: typeof categories | (() => typeof categories) = categories,
  labels: string[] = [],
) => {
  vi.mocked(api.get).mockImplementation(async (url: string, config) => {
    if (url === "/api/projects") return { data: projectList };
    if (url === "/api/auth/me") return { data: { user: { login: "oscar" } } };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Owner", permissions: ["projects:create", "projects:write", "stacks:write", "deploys:write", "tickets:read", "tickets:write"] } };
    const projectMatch = /^\/api\/projects\/([^/]+)$/.exec(url);
    if (projectMatch) return { data: projectList.find((p) => p.id === projectMatch[1]) };
    if (url.startsWith("/api/categories")) {
      const list = typeof categoryList === "function" ? categoryList() : categoryList;
      return { data: list.filter((c) => c.project_id === (config?.params as { project_id?: string } | undefined)?.project_id) };
    }
    if (url.startsWith("/api/statuses")) return { data: statuses };
    if (url.startsWith("/api/ticket-types")) return { data: ticketTypes };
    if (url.startsWith("/api/tickets/labels")) return { data: labels };
    if (url === "/api/ticket-views") return { data: [] };
    return tickets ? { data: tickets } : new Promise(() => {});
  });
};

// Reassigned (not pushed) on create so the refetch returns a fresh array; React Query's structural sharing would swallow an in-place mutation.
const mockCategoryCreate = () => {
  let current = [...categories];
  mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1")], projects, () => current);
  vi.mocked(api.post).mockImplementation((url: string, body) => {
    if (url !== "/api/categories") return Promise.resolve({ data: {} });
    const created = { id: "c-2", ...(body as { project_id: string; name: string }), position: 1, created_at: "", updated_at: "" };
    current = [...current, created];
    return Promise.resolve({ data: created });
  });
};

// The New ticket dialog waits on the editor's chunk; loading it once here keeps each case waiting on the dialog, not on transforming the editor under full-suite load.
beforeAll(async () => {
  await loadTicketForm();
}, 60_000);

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.patch).mockReset();
  // Last-viewed project is read from this store (ticket 08); start every test from a clean slate so redirect targets are deterministic.
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedProjectId: "" });
  useWorkspaceStore.persist.clearStorage();
  localStorage.clear();
  useBoardStore.setState({ doneOpen: false });
});

describe("BoardPage", () => {
  it("resolves a prefix URL (/board/BE) to the same project as its id, case-insensitively", async () => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open")]);
    renderPage("/acme/board/be");
    expect(await screen.findByText("Fix login")).toBeInTheDocument();
    expect(screen.getByText("Backend")).toBeInTheDocument();
  });

  it("shows a not-found state for a token matching no project, instead of an empty board", async () => {
    mockGet([]);
    renderPage("/acme/board/project-general-randomstring");
    expect(await screen.findByText("Project not found")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /go to your board/i })).toHaveAttribute("href", "/acme/board");
  });

  it("filters by category", async () => {
    const user = userEvent.setup();
    mockGet([
      ticket("t-1", "p-1", "Fix login", "open", "c-1"),
      ticket("t-2", "p-1", "Wire FTS", "open"),
    ]);
    renderPage();

    await openFilterPopover(user);
    await user.click(screen.getByRole("button", { name: "Uncategorized" }));
    expect(screen.getByText("Wire FTS")).toBeInTheDocument();
    expect(screen.queryByText("Fix login")).not.toBeInTheDocument();
  });

  it("creates a ticket through the relocated dialog", async () => {
    const user = userEvent.setup();
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1")]);
    vi.mocked(api.post).mockResolvedValue({
      data: ticket("t-2", "p-1", "Ship board create", "open"),
    });
    renderPage();

    await openCreateMenuItem(user, "New ticket");
    await user.type(await screen.findByLabelText("Title"), "Ship board create");
    await user.click(screen.getByRole("button", { name: "Create ticket" }));

    await waitFor(() =>
      expect(api.post).toHaveBeenCalledWith("/api/tickets", {
        title: "Ship board create",
        body: "",
        project_id: "p-1",
        doc_id: "",
        developer: "",
        tester: "",
        category_id: "",
        type_id: "ticket-type-task",
      }),
    );
  });

  it.each([
    ["Open", "moves it there when it landed in another column", "p-1", "done", [["/api/tickets/t-9/status", { status: "open" }]]],
    ["Review", "leaves it when it landed there", "p-1", "review", []],
    ["Review", "leaves it when it was made in another project, whose columns are its own", "p-2", "fe-first", []],
  ])("a ticket added from the %s column: %s", async (column, _, projectId, status, moves) => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open")]);
    const answer = vi.mocked(api.get).getMockImplementation()!;
    const review = { ...statuses[0]!, id: "review", name: "Review", position: 2 };
    vi.mocked(api.get).mockImplementation(async (url, config) => (url.startsWith("/api/statuses") ? { data: [...statuses, review] } : answer(url, config)));
    vi.mocked(api.post).mockResolvedValue({ data: ticket("t-9", projectId, "Add search", status) });
    vi.mocked(api.patch).mockResolvedValue({ data: ticket("t-9", projectId, "Add search", "open") });
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByRole("button", { name: `New ticket in ${column}` }));
    await user.type(await screen.findByLabelText("Title"), "Add search");
    await user.click(screen.getByRole("button", { name: "Create ticket" }));

    await waitFor(() => expect(screen.queryByRole("button", { name: "Create ticket" })).not.toBeInTheDocument());
    await act(async () => {});
    expect(vi.mocked(api.patch).mock.calls.map(([url, body]) => [url, body])).toEqual(moves);
  });

  it("leaves a new ticket where it landed when its column was deleted while the dialog was open", async () => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open")]);
    vi.mocked(api.post).mockResolvedValue({ data: ticket("t-9", "p-1", "Add search", "done") });
    const user = userEvent.setup();
    const { client } = renderPage();
    await user.click(await screen.findByRole("button", { name: "New ticket in Open" }));
    await user.type(await screen.findByLabelText("Title"), "Add search");
    act(() => void client.setQueriesData({ queryKey: [getProjectStatusesKey] }, statuses.slice(1)));
    await user.click(screen.getByRole("button", { name: "Create ticket" }));

    await waitFor(() => expect(screen.queryByRole("button", { name: "Create ticket" })).not.toBeInTheDocument());
    await act(async () => {});
    expect(api.patch).not.toHaveBeenCalled();
  });

  it("creates a category for the scoped project and shows it as a swimlane", async () => {
    const user = userEvent.setup();
    mockCategoryCreate();
    renderPage();

    await openCreateMenuItem(user, "New category");
    await pickOption(user, "Project", "Backend");
    await user.type(screen.getByLabelText("Name"), "Sprint 2");
    await user.click(screen.getByRole("button", { name: "Create category" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/categories", { project_id: "p-1", name: "Sprint 2", color: "" }));
    expect(await screen.findByRole("region", { name: "Sprint 2 swimlane" })).toBeInTheDocument();
  });

  it("does not show a swimlane for a category outside the scoped project", async () => {
    const user = userEvent.setup();
    mockCategoryCreate();
    renderPage("/acme/board/p-1");
    expect(await screen.findByText("Fix login")).toBeInTheDocument();

    await openCreateMenuItem(user, "New category");
    await pickOption(user, "Project", "Frontend");
    await user.type(screen.getByLabelText("Name"), "Sprint 2");
    await user.click(screen.getByRole("button", { name: "Create category" }));

    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/categories", { project_id: "p-2", name: "Sprint 2", color: "" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    expect(screen.queryByRole("region", { name: "Sprint 2 swimlane" })).not.toBeInTheDocument();
  });

  it("shows the create-first-ticket empty state on a pristine board — the URL scope is not a filter", async () => {
    mockGet([], projects, []);
    renderPage();
    expect(await screen.findByText("No tickets yet. Create one to start the board.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Filter" })).toBeInTheDocument();
  });

  it("does not show the empty state while tickets are still loading", async () => {
    mockGet(null);
    renderPage();
    expect(await screen.findByText("Loading board…")).toBeInTheDocument();
    expect(screen.queryByText("No tickets yet. Create one to start the board.")).not.toBeInTheDocument();
    expect(screen.queryByText("No tickets match these filters.")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Filter" })).not.toBeInTheDocument();
  });
});

describe("BoardPage project-scoped route", () => {
  it("groups the URL project's tickets into swimlanes and status columns, hides the Projects filter, and titles the page with it", async () => {
    const user = userEvent.setup();
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1"), ticket("t-2", "p-2", "Wire FTS", "open")]);
    renderPage("/acme/board/p-1");

    expect(await screen.findByText("Fix login")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Sprint 1 swimlane" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Done column in Sprint 1" })).toBeInTheDocument();
    expect(screen.queryByText("Wire FTS")).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Backend" })).toBeInTheDocument();
    await openFilterPopover(user);
    expect(screen.queryByRole("button", { name: "Filter by Backend" })).not.toBeInTheDocument();
  });
});

describe("BoardPage ticket load", () => {
  it("shows no count of Done, and no empty board, while the done tickets are on their way", async () => {
    mockGet([]);
    const answer = vi.mocked(api.get).getMockImplementation() as typeof api.get;
    let bringDone: () => void = () => undefined;
    const done = new Promise<void>((resolve) => { bringDone = resolve; });
    vi.mocked(api.get).mockImplementation(async (url, config) => {
      if (url !== "/api/tickets" || (config?.params as { open?: boolean }).open) return answer(url, config);
      await done;
      return { data: [ticket("t-9", "p-1", "Ship it", "done", "c-1")] } as never;
    });
    renderPage();

    expect(await screen.findByRole("button", { name: "Show Done, tickets loading" })).toBeInTheDocument();
    expect(screen.getByText("0 open tickets")).toBeInTheDocument();
    expect(screen.queryByText(/No tickets (yet|match)/)).not.toBeInTheDocument();

    bringDone();
    expect(await screen.findByRole("button", { name: "Show Done, 1 tickets" })).toBeInTheDocument();
    expect(screen.getByText("1 ticket")).toBeInTheDocument();
    expect(screen.getByText("1/1 done")).toBeInTheDocument();
  });

  it("reads only the open project's tickets, without bodies, never the whole workspace's list", async () => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1")]);
    renderPage("/acme/board/p-1");

    expect(await screen.findByText("Fix login")).toBeInTheDocument();
    const lists = vi.mocked(api.get).mock.calls.filter(([url]) => url === "/api/tickets");
    expect(lists.map(([, config]) => config?.params)).toEqual([{ project_id: "p-1", without: "body", open: true }, { project_id: "p-1", without: "body" }]);
  });
});

// The unscoped /board route redirects to a real project's board rather than rendering a mixed board, since statuses/ticket_types are project-scoped (ticket 08).
describe("BoardPage routing", () => {
  it("redirects to the last-viewed project from the workspace store", async () => {
    useWorkspaceStore.getState().selectProject("p-2");
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1"), ticket("t-2", "p-2", "Wire FTS", "open")]);
    renderPage("/acme/board");

    expect(await screen.findByText("Wire FTS")).toBeInTheDocument();
    expect(screen.queryByText("Fix login")).not.toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Frontend" })).toBeInTheDocument();
  });

  it("falls back to the first project by position when nothing is remembered", async () => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1"), ticket("t-2", "p-2", "Wire FTS", "open")]);
    renderPage("/acme/board");

    expect(await screen.findByText("Fix login")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Backend" })).toBeInTheDocument();
  });

  it("falls back to the first project by position when the remembered project no longer exists", async () => {
    useWorkspaceStore.getState().selectProject("p-deleted");
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1"), ticket("t-2", "p-2", "Wire FTS", "open")]);
    renderPage("/acme/board");

    expect(await screen.findByText("Fix login")).toBeInTheDocument();
    expect(await screen.findByRole("heading", { name: "Backend" })).toBeInTheDocument();
  });

  it("shows the create-first-project empty state when the workspace has zero projects", async () => {
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mockGet([], []);
    renderPage("/acme/board");

    expect(await screen.findByText("No projects yet")).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(await screen.findByRole("link", { name: "New project" }));
    expect(await screen.findByText("project-wizard")).toBeInTheDocument();
  });

  it("remembers the project it lands on for the next unscoped visit", async () => {
    mockGet([ticket("t-1", "p-1", "Fix login", "open", "c-1")]);
    renderPage("/acme/board/p-2");

    await screen.findByRole("heading", { name: "Frontend" });
    expect(useWorkspaceStore.getState().selectedProjectId).toBe("p-2");
  });

  it("shows an error state when the project list itself fails to load", async () => {
    vi.mocked(api.get).mockRejectedValue(new Error("boom"));
    renderPage("/acme/board");
    expect(await screen.findByText("Couldn't load the board.")).toBeInTheDocument();
  });
});

describe("BoardPage filters", () => {
  it("filters by developer", async () => {
    const user = userEvent.setup();
    mockGet([
      ticket("t-1", "p-1", "Fix login", "open", "c-1", "alice"),
      ticket("t-2", "p-1", "Wire FTS", "open", "c-1", "bob"),
    ]);
    renderPage();
    // Developers filter from the avatar stack beside the Filter button, not from the popover.
    await user.click(await screen.findByRole("button", { name: "Developer alice" }));
    expect(screen.getByText("Fix login")).toBeInTheDocument();
    expect(screen.queryByText("Wire FTS")).not.toBeInTheDocument();
  });

  it("filters by status and clears the filter", async () => {
    const user = userEvent.setup();
    mockGet([
      ticket("t-1", "p-1", "Fix login", "open", "c-1"),
      ticket("t-2", "p-1", "Wire FTS", "done", "c-1"),
    ]);
    useBoardStore.setState({ doneOpen: true });
    renderPage();
    await openFilterPopover(user);
    await user.click(screen.getByRole("button", { name: "Done" }));
    expect(screen.getByText("Wire FTS")).toBeInTheDocument();
    expect(screen.queryByText("Fix login")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Clear filter/ }));
    expect(screen.getByText("Fix login")).toBeInTheDocument();
    expect(screen.getByText("Wire FTS")).toBeInTheDocument();
  });
});

describe("BoardPage label filter", () => {
  it("filters by label", async () => {
    const user = userEvent.setup();
    mockGet(
      [
        { ...ticket("t-1", "p-1", "Fix login", "open", "c-1"), labels: ["bug"] },
        { ...ticket("t-2", "p-1", "Wire FTS", "open", "c-1"), labels: [] },
      ],
      projects,
      categories,
      ["bug"],
    );
    renderPage();

    await openFilterPopover(user);
    await user.click(screen.getByRole("button", { name: "bug" }));
    expect(screen.getByText("Fix login")).toBeInTheDocument();
    expect(screen.queryByText("Wire FTS")).not.toBeInTheDocument();
  });
});

describe("BoardPage live updates", () => {
  it("re-renders only the changed ticket's card, and no stage header cell, when a refetch brings one changed ticket", async () => {
    const tickets = [
      ticket("t-1", "p-1", "Fix login", "open", "c-1"),
      ticket("t-2", "p-1", "Wire FTS", "open", "c-1"),
      ticket("t-3", "p-1", "Ship search", "done", "c-1"),
      ticket("t-4", "p-1", "Tidy logs", "open"),
      ticket("t-5", "p-1", "Rotate keys", "done"),
    ];
    // A refetch hands back fresh objects for every ticket, as the network does.
    mockGet(structuredClone(tickets));
    useBoardStore.setState({ doneOpen: true });
    const { client } = renderPage();
    expect(await screen.findByText("Rotate keys")).toBeInTheDocument();

    mockGet(structuredClone(tickets).map((t) => (t.id === "t-1" ? { ...t, title: "Fix login flow" } : t)));
    sortable.calls = 0;
    await act(() => client.invalidateQueries({ queryKey: [getTicketsByProjectKey] }));

    expect(await screen.findByText("Fix login flow")).toBeInTheDocument();
    expect(sortable.calls).toBe(1);
  });
});
