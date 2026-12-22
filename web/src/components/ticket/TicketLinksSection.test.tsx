import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LinkedTicket } from "@nexul/client-core/ticketLinks";

import { api } from "@/api/client";
import { TicketLinksSection } from "@/components/ticket/TicketLinksSection";
import type { Ticket } from "@/models/Ticket";
import type { TicketLinkSet } from "@/models/TicketLink";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { memberWho, withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(() => "that would form a cycle"),
}));

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("sonner", () => ({ toast }));

const linked = (id: string, number: number, title: string, done = false, finished = false): LinkedTicket => ({
  id,
  project_id: "p-1",
  prefix: "BKS",
  number,
  title,
  status: "open",
  done,
  finished,
});

const emptySet: TicketLinkSet = {
  found_in: null,
  origin_unknown: false,
  bugs_found: [],
  blocked_by: [],
  blocks: [],
  blocked: false,
  parent: null,
  children: [],
};

const ticket: Ticket = {
  id: "t-1",
  project_id: "p-1",
  category_id: "",
  type_id: "tt-task",
  title: "frontend /books",
  body: "",
  status: "st-progress" as Ticket["status"],
  position: 0,
  number: 1,
  doc_id: "",
  developer: "",
  tester: "",
  developer_id: "",
  tester_id: "",
  reporter: { kind: "user", login: "onik97" },
  due_on: "",
  created_at: "2026-09-01T00:00:00Z",
  updated_at: "2026-09-01T00:00:00Z",
  labels: null,
};

const statuses = [
  { id: "st-progress", name: "Doing", kind: "progress" },
  { id: "st-shipped", name: "Shipped", kind: "done" },
];

const mockApi = (set: TicketLinkSet) => {
  vi.mocked(api.get).mockImplementation(withOwner(async (url: string) => {
    if (url === "/api/tickets/t-1/ticket-links") return { data: set };
    if (url === "/api/statuses") return { data: statuses };
    if (url === "/api/ticket-types") {
      return { data: [{ id: "tt-task", name: "task", body_template: "" }, { id: "tt-bug", name: "Bug", body_template: "## Steps" }] };
    }
    if (url === "/api/tickets") {
      return { data: [{ id: "t-1", project_id: "p-1", number: 1, title: "frontend /books" }, { id: "t-2", project_id: "p-1", number: 2, title: "backend /books" }] };
    }
    if (url === "/api/projects") return { data: [{ id: "p-1", prefix: "BKS", name: "Books" }] };
    if (url === "/api/docs/doc-1") return { data: { id: "doc-1", project_id: "p-1", title: "Books spec" } };
    if (url === "/api/docs") {
      return {
        data: [
          { id: "doc-1", project_id: "p-1", title: "Books spec", can_open: true, archived: false },
          { id: "doc-2", project_id: "p-1", title: "Books research", can_open: true, archived: false },
          { id: "doc-3", project_id: "p-1", title: "Books archive", can_open: true, archived: true },
          { id: "doc-4", project_id: "p-1", title: "Books private", can_open: false, archived: false },
        ],
      };
    }
    return { data: [] };
  }));
};

const renderSection = (overrides: Partial<Ticket> = {}) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <TicketLinksSection ticket={{ ...ticket, ...overrides }} />
        <ContextAwareConfirmation.ConfirmationRoot />
      </MemoryRouter>
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.resetAllMocks();
});

describe("TicketLinksSection", () => {
  it("shows an empty row with no links", async () => {
    mockApi(emptySet);
    renderSection();
    expect(await screen.findByText("No links yet.")).toBeInTheDocument();
  });

  it("shows both directions and marks which blockers are done", async () => {
    mockApi({
      ...emptySet,
      blocked_by: [linked("t-2", 2, "backend /books"), linked("t-3", 3, "auth", true)],
      blocks: [linked("t-4", 4, "mobile /books")],
      found_in: linked("t-5", 5, "books v1", true),
      blocked: true,
    });
    renderSection();
    expect(await screen.findByText("Blocked by")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /BKS-2/ })).toHaveAttribute("href", "/acme/tickets/BKS-2");
    expect(screen.getByRole("img", { name: "Not done yet" })).toBeInTheDocument();
    expect(screen.getAllByRole("img", { name: "Done" })).toHaveLength(2);
    expect(screen.getByText("Blocks")).toBeInTheDocument();
    expect(screen.getByText("Found in")).toBeInTheDocument();
  });

  it("clears a blocker whose pull request merged before it reaches done", async () => {
    mockApi({ ...emptySet, blocked_by: [linked("t-2", 2, "backend /books", false, true)], blocked: false });
    renderSection();
    expect(await screen.findByText("Blocked by (all clear)")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "Merged" })).toBeInTheDocument();
    expect(screen.queryByRole("img", { name: "Not done yet" })).not.toBeInTheDocument();
  });

  it("shows the key and title in a row and opens the description on keyboard focus", async () => {
    mockApi({ ...emptySet, blocks: [linked("t-4", 4, "mobile /books")] });
    const body = JSON.stringify({ type: "doc", content: [{ type: "paragraph", content: [{ type: "text", text: "Port the list to mobile." }] }] });
    const get = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(withOwner(async (url: string) =>
      url === "/api/tickets/t-4" ? { data: { ...ticket, id: "t-4", title: "mobile /books", body } } : get(url),
    ));
    renderSection();
    const key = await screen.findByRole("link", { name: /BKS-4/ });
    expect(key).toHaveTextContent(/^BKS-4mobile \/books$/);
    act(() => key.focus());
    expect(await screen.findByText("Port the list to mobile.")).toBeInTheDocument();
  });

  it("locks the × beside a sub-ticket merged into another ticket, whose own links wait for its un-merge", async () => {
    mockApi({ ...emptySet, children: [{ ...linked("t-3", 3, "login timeout", true), merged: true }, linked("t-4", 4, "retry")] });
    renderSection();
    expect(await screen.findByRole("button", { name: "Remove link to BKS-3" })).toHaveAccessibleDescription("BKS-3 is merged into another ticket. Un-merge it first.");
    expect(screen.getByRole("button", { name: "Remove link to BKS-4" })).not.toHaveAttribute("aria-disabled");
  });

  it("locks what a merged ticket's links refuse, says why, and leaves un-merge and the links others hold", async () => {
    mockApi({
      ...emptySet,
      merged_into: linked("t-9", 9, "books v2"),
      parent: linked("t-3", 3, "books"),
      blocked_by: [linked("t-2", 2, "backend /books")],
      blocks: [linked("t-4", 4, "mobile /books")],
      found_in: linked("t-5", 5, "books v1"),
      blocked: true,
    });
    renderSection();
    await screen.findByText("Merged into");
    for (const name of ["Add a link", "Remove link to BKS-3", "Remove link to BKS-2", "Remove link to BKS-5"]) {
      const button = screen.getByRole("button", { name });
      expect(button).toHaveAttribute("aria-disabled", "true");
      expect(button).toHaveAccessibleDescription("Merged into BKS-9. Un-merge it first.");
      await userEvent.click(button);
    }
    expect(api.delete).not.toHaveBeenCalled();
    expect(screen.queryByText("Blocked by…")).not.toBeInTheDocument();
    for (const name of ["Un-merge from BKS-9", "Remove link to BKS-4"]) {
      expect(screen.getByRole("button", { name })).not.toHaveAttribute("aria-disabled");
    }
  });

  it("removes a blocker and a found-in link", async () => {
    mockApi({ ...emptySet, blocked_by: [linked("t-2", 2, "backend /books")], found_in: linked("t-5", 5, "books v1"), blocked: true });
    vi.mocked(api.delete).mockResolvedValue({ data: emptySet });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Remove link to BKS-2" }));
    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1/blocked-by/t-2");
    await user.click(screen.getByRole("button", { name: "Remove link to BKS-5" }));
    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1/found-in");
  });

  it("shows and removes the origin-unknown marker", async () => {
    mockApi({ ...emptySet, origin_unknown: true });
    vi.mocked(api.delete).mockResolvedValue({ data: emptySet });
    const user = userEvent.setup();
    renderSection();
    expect(await screen.findByText("Origin unknown")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Remove origin unknown" }));
    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-1/found-in");
  });

  it("adds a blocker picked from the ticket list, excluding the ticket itself", async () => {
    mockApi(emptySet);
    vi.mocked(api.post).mockResolvedValue({ data: emptySet });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Add a link" }));
    await user.click(screen.getByRole("button", { name: /Blocked by/ }));
    const options = await screen.findAllByRole("button", { name: /BKS-/ });
    expect(options).toHaveLength(1);
    expect(within(options[0]!).getByText("BKS-2")).toBeInTheDocument();
    await user.click(options[0]!);
    expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/blocked-by", { blocker_id: "t-2" });
  });

  it("marks a ticket in another project of the workspace as blocked by this one, found by a workspace search", async () => {
    mockApi(emptySet);
    const get = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(withOwner(async (url: string) => {
      if (url === "/api/projects") return { data: [{ id: "p-1", prefix: "BKS" }, { id: "p-2", prefix: "API" }] };
      if (url === "/api/search") {
        return {
          data: {
            hits: [
              { type: "ticket", id: "t-2", title: "backend /books", hint: "BKS-2", in_body: false, updated_at: "" },
              { type: "ticket", id: "t-3", title: "books endpoint", hint: "API-3", in_body: false, updated_at: "" },
            ],
            more: [],
          },
        };
      }
      return get(url);
    }));
    vi.mocked(api.post).mockResolvedValue({ data: emptySet });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Add a link" }));
    await user.click(screen.getByRole("button", { name: /^Blocks/ }));
    await user.type(screen.getByRole("textbox", { name: "Search tickets" }), "books");
    const options = await screen.findAllByRole("button", { name: /books/ });
    expect(options.map((o) => o.textContent)).toEqual(["BKS-2backend /books", "API-3books endpoint"]);
    await user.click(options[1]!);
    expect(api.post).toHaveBeenCalledWith("/api/tickets/t-3/blocked-by", { blocker_id: "t-1" });
  });

  it("removes a link from the Blocks group on the ticket that holds it", async () => {
    mockApi({ ...emptySet, blocks: [linked("t-4", 4, "mobile /books")] });
    vi.mocked(api.delete).mockResolvedValue({ data: emptySet });
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Remove link to BKS-4" }));
    expect(api.delete).toHaveBeenCalledWith("/api/tickets/t-4/blocked-by/t-1");
  });

  it("sets found-in from the picker and toasts a refused link", async () => {
    mockApi(emptySet);
    vi.mocked(api.put).mockRejectedValue(new Error("conflict"));
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Add a link" }));
    await user.click(screen.getByRole("button", { name: /Found in/ }));
    await user.click(await screen.findByRole("button", { name: /BKS-2/ }));
    expect(api.put).toHaveBeenCalledWith("/api/tickets/t-1/found-in", { origin_id: "t-2" });
    await vi.waitFor(() => expect(toast.error).toHaveBeenCalledWith("that would form a cycle"));
  });

  it("shows the source doc as a link to it and clears it", async () => {
    mockApi(emptySet);
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticket, doc_id: "" } });
    const user = userEvent.setup();
    renderSection({ doc_id: "doc-1" });
    expect(await screen.findByRole("link", { name: "Books spec" })).toHaveAttribute("href", "/acme/docs/BKS/doc-1");
    expect(screen.queryByText("No links yet.")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Remove source doc" }));
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/source", { doc_id: "" });
  });

  it("sets the source from the project's open docs, leaving out the current, archived, and unopenable ones", async () => {
    mockApi(emptySet);
    vi.mocked(api.patch).mockResolvedValue({ data: { ...ticket, doc_id: "doc-2" } });
    const user = userEvent.setup();
    renderSection({ doc_id: "doc-1" });
    await user.click(await screen.findByRole("button", { name: "Add a link" }));
    await user.click(screen.getByRole("button", { name: /Source doc/ }));
    await user.type(screen.getByRole("textbox", { name: "Search docs" }), "books");
    const options = await screen.findAllByRole("button", { name: /Books/ });
    expect(options.map((o) => o.textContent)).toEqual(["Books research"]);
    await user.click(options[0]!);
    expect(api.patch).toHaveBeenCalledWith("/api/tickets/t-1/source", { doc_id: "doc-2" });
  });

  it("files a new sub-ticket from the + menu under this ticket", async () => {
    const user = userEvent.setup();
    mockApi(emptySet);
    const rest = vi.mocked(api.get).getMockImplementation()!;
    vi.mocked(api.get).mockImplementation(async (url: string, ...more: unknown[]) =>
      /^\/api\/workspaces\/[^/]+\/me$/.test(url) ? { data: memberWho(["tickets:read", "tickets:write"], false) } : rest(url, ...(more as [])),
    );
    vi.mocked(api.post).mockResolvedValue({ data: { ...ticket, id: "t-9", number: 9, title: "Card form" } });
    renderSection();
    await user.click(await screen.findByRole("button", { name: "Add a link" }));
    await user.click(await screen.findByRole("button", { name: "New sub-ticket…" }));
    expect(await screen.findByRole("heading", { name: "New sub-ticket" })).toBeInTheDocument();
    await user.type(await screen.findByLabelText("Title"), "Card form");
    await user.click(screen.getByRole("button", { name: "Create ticket" }));
    await vi.waitFor(() =>
      expect(api.post).toHaveBeenCalledWith("/api/tickets", expect.objectContaining({ title: "Card form", project_id: "p-1", parent_id: "t-1" })),
    );
  });
});
