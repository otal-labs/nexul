import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
// Loaded up front: the dialog imports the form on first open, and tiptap can outlast findBy on a busy machine.
import "@/components/ticket/CreateTicketForm";
import { useMessageTicketDialog } from "@/hooks/useMessageTicketDialog";
import type { Message } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("@/hooks/useTicketProjects", () => ({ useTicketProjects: () => [{ id: "p-2", name: "Frontend" }] }));

const message = { id: "m-1", body: "Login loops\nSafari only" } as Message;

const Opener = () => {
  const file = useMessageTicketDialog();
  return <button onClick={() => void file?.(message)}>Open</button>;
};

const openDialog = async () => {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <Opener />
    </QueryClientProvider>,
  );
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: "Open" }));
  await screen.findByRole("button", { name: "task" });
  return user;
};

const sentBody = () => vi.mocked(api.post).mock.calls[0]?.[1] as Record<string, unknown>;

describe("useMessageTicketDialog", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.startsWith("/api/projects")) return { data: [{ id: "p-1", name: "Backend" }, { id: "p-2", name: "Frontend" }] };
      if (url.startsWith("/api/ticket-types")) return { data: [{ id: "tt-task", name: "task", position: 0, body_template: "## What needs doing" }] };
      return { data: [] };
    });
    vi.mocked(api.post).mockResolvedValue({ data: { ticket: { id: "t-1", title: "Login loops", body: "" }, joined: false } });
  });

  it("opens the New ticket dialog filled from the message and leaves an untouched quote to the server", async () => {
    const user = await openDialog();
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveValue("Login loops");
    expect(screen.getByRole("textbox", { name: "Body" })).toHaveTextContent("Safari only");
    expect(screen.getByText(/everyone who can see Frontend's board/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Frontend" }));
    expect(screen.queryByRole("button", { name: "Backend" })).not.toBeInTheDocument();
    await user.keyboard("{Escape}");

    await user.click(screen.getByRole("button", { name: "Create ticket" }));
    await waitFor(() => expect(api.post).toHaveBeenCalledOnce());
    expect(api.post).toHaveBeenCalledWith("/api/tickets/from-message", expect.anything());
    expect(sentBody()).toMatchObject({ message_id: "m-1", project_id: "p-2", title: "Login loops", type_id: "tt-task" });
    expect(sentBody().body).toBeUndefined();
  });

  const pasteAndCreate = async (joined: boolean) => {
    globalThis.URL.createObjectURL = vi.fn(() => "blob:staged-1");
    globalThis.URL.revokeObjectURL = vi.fn();
    const source = { type: "paragraph", content: [{ type: "text", text: "From alice in chat." }] };
    const ticket = { id: "t-1", title: "Login loops", body: JSON.stringify({ type: "doc", content: [source] }) };
    const get = vi.mocked(api.get).getMockImplementation();
    vi.mocked(api.get).mockImplementation(async (url, config) => (url === "/api/tickets/t-1" ? { data: ticket } : get?.(url, config)));
    vi.mocked(api.post).mockImplementation(async (url: string) => {
      if (url === "/api/tickets/from-message") return { data: { ticket, joined } };
      if (url === "/api/attachments") return { data: { id: "a-7", name: "shot.png", content_type: "image/png", size: 3 } };
      return { data: { chips: [] } };
    });
    vi.mocked(api.patch).mockResolvedValue({ data: ticket });
    const user = await openDialog();
    fireEvent.paste(screen.getByRole("textbox", { name: "Body" }), {
      clipboardData: { files: [new File(["png"], "shot.png", { type: "image/png" })], items: [], types: ["Files"], getData: () => "" },
    });
    await user.click(screen.getByRole("button", { name: "Create ticket" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
  };

  it("keeps the author and link the server added when a pasted image is saved into the ticket", async () => {
    await pasteAndCreate(false);
    await waitFor(() => expect(api.patch).toHaveBeenCalled());
    const saved = (vi.mocked(api.patch).mock.calls[0]?.[1] as { body: string }).body;
    expect(saved).toContain("From alice in chat.");
    expect(saved).toContain('"src":"/api/attachments/a-7"');
  });

  it("puts nothing pasted here on a ticket someone else already filed from the message", async () => {
    await pasteAndCreate(true);
    expect(vi.mocked(api.post).mock.calls.map(([url]) => url)).not.toContain("/api/attachments");
    expect(api.patch).not.toHaveBeenCalled();
  });
});
