import { fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { MentionChipData } from "@nexul/client-core/mention";

import { api } from "@/api/client";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(),
}));

const structuredWithMention = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"see "},{"type":"mention","attrs":{"type":"ticket","id":"t-1","label":"old title"}},{"type":"text","text":" now"}]}]}`;

const chips: MentionChipData[] = [
  { type: "ticket", id: "t-1", title: "Fix the bug", status: "in_progress", status_label: "In progress", can_open: true },
  { type: "doc", id: "d-2", title: "Secret vault", can_open: false },
];

const renderBody = (body: string) =>
  renderWithClient(
    <MemoryRouter>
      <DocBodyView body={body} />
    </MemoryRouter>,
  );

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  // MentionChip reads the selected workspace's template off the workspace list; the default renders like the old fixed chip.
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1", selectedWorkspaceSlug: "acme" });
  vi.mocked(api.get).mockResolvedValue({
    data: [{ id: "ws-1", name: "Acme", slug: "acme", mention_chip_template: "{ticket.Ticket} {ticket.Status}", created_at: "", updated_at: "" }],
  });
  vi.mocked(api.post).mockReset();
});

describe("DocBodyView", () => {
  it("reads as a document, never as an empty text box a screen reader would offer to fill", async () => {
    renderBody("# Rollout\n\nShip behind the flag first.");
    expect(await screen.findByText("Ship behind the flag first.")).toBeInTheDocument();
    expect([screen.queryByRole("textbox"), screen.getByRole("document")]).toEqual([null, expect.anything()]);
  });

  it("shows the body as someone else just saved it, whichever form it is stored in", async () => {
    const { rerender } = renderBody("Ship behind the flag first.");
    expect(await screen.findByText("Ship behind the flag first.")).toBeInTheDocument();
    const shows = (body: string) => rerender(<MemoryRouter><DocBodyView body={body} /></MemoryRouter>);
    shows("Ship it to everyone.");
    expect(await screen.findByText("Ship it to everyone.")).toBeInTheDocument();
    expect(screen.queryByText("Ship behind the flag first.")).not.toBeInTheDocument();
    shows('{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Rolled back."}]}]}');
    expect(await screen.findByText("Rolled back.")).toBeInTheDocument();
  });

  it("renders prose from structured JSON", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody(structuredWithMention);
    await screen.findByRole("link", { name: /Fix the bug/ });
    expect(document.querySelector(".tiptap")?.textContent).toContain("see");
  });

  it("another body opening and closing over it leaves its mentions linked", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    const page = (over: boolean) => (
      <MemoryRouter>
        <DocBodyView body={structuredWithMention} />
        {over && <DocBodyView body="A new ticket" />}
      </MemoryRouter>
    );
    const { rerender } = renderWithClient(page(false));
    await screen.findByRole("link", { name: /Fix the bug/ });

    rerender(page(true));
    expect(await screen.findByText("A new ticket")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Fix the bug/ })).toBeInTheDocument();
    rerender(page(false));

    expect(screen.queryByText("A new ticket")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Fix the bug/ })).toBeInTheDocument();
  });

  it("shows a task item's state in a read-only body and refuses a click on it", async () => {
    renderBody("- [ ] open\n- [x] done");
    const [open, done] = (await screen.findAllByRole("checkbox")) as HTMLInputElement[];
    expect([open?.checked, done?.checked]).toEqual([false, true]);

    fireEvent.click(open as HTMLInputElement);
    fireEvent.click(done as HTMLInputElement);

    expect([open?.checked, done?.checked]).toEqual([false, true]);
  });

  it("resolves all mention refs of the render in one batched request", async () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"type":"ticket","id":"t-1","label":"a"}},{"type":"text","text":" "},{"type":"mention","attrs":{"type":"doc","id":"d-2","label":"b"}}]}]}`;
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody(body);

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith("/api/mentions/resolve", {
        refs: [
          { type: "ticket", id: "t-1" },
          { type: "doc", id: "d-2" },
        ],
        workspace_id: "ws-1",
      });
    });
    expect(api.post).toHaveBeenCalledTimes(1);
  });

  it("shows a link to a ticket in this workspace as its pill, leaving board and outside links as links", async () => {
    const origin = window.location.origin;
    vi.mocked(api.post).mockResolvedValue({ data: { chips: [{ ...chips[0], id: "ERF-7" }] } });
    renderBody(`See [the ticket](${origin}/acme/tickets/ERF-7) on the [board](${origin}/acme/board) or [Example](https://example.com).`);

    expect(await screen.findByRole("link", { name: /Fix the bug/ })).toHaveAttribute("data-mention-id", "ERF-7");
    expect(screen.getByRole("link", { name: "board" })).toHaveAttribute("href", `${origin}/acme/board`);
    expect(screen.getByRole("link", { name: "Example" })).toHaveAttribute("href", "https://example.com");
    expect(api.post).toHaveBeenCalledWith("/api/mentions/resolve", { refs: [{ type: "ticket", id: "ERF-7" }], workspace_id: "ws-1" });
  });

  it("hydrates chips with live title, status label, and clickability", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody(structuredWithMention);

    const link = await screen.findByRole("link", { name: /Fix the bug/ });
    expect(link).toHaveAttribute("href", "/acme/tickets/t-1");
    expect(link).toHaveTextContent("Fix the bug · In progress");
  });

  it("keeps inaccessible chips inert with title disclosed", async () => {
    const body = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"type":"doc","id":"d-2","label":"old"}}]}]}`;
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody(body);

    const inert = await screen.findByTestId("mention-chip");
    expect(inert).toHaveAttribute("data-can-open", "false");
    expect(inert).toHaveTextContent("Secret vault");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("parses canonical markdown internal links in legacy bodies into live chips", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody("per [Fix the bug](/tickets/t-1) now");

    const link = await screen.findByRole("link", { name: /Fix the bug/ });
    expect(link).toHaveAttribute("href", "/acme/tickets/t-1");
  });

  it("leaves external links as plain links", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody("see [site](https://example.com) please");

    await screen.findByRole("link", { name: "site" });
    expect(screen.getByRole("link", { name: "site" })).toHaveAttribute("href", "https://example.com");
    expect(api.post).not.toHaveBeenCalled();
  });

  it("resolves nothing for bodies without mentions", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { chips } });
    renderBody("just prose");

    await screen.findByText("just prose");
    expect(api.post).not.toHaveBeenCalled();
  });
});
