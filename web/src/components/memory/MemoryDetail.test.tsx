import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { MemoryDetail } from "@/components/memory/MemoryDetail";
import type { Memory } from "@/models/Memory";
import { useMemoryDraftStore } from "@/stores/memoryDraftStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { asOwner, asReader, settle } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put, post: mocks.post }, errorMessage: () => "error" }));

vi.mock("@/components/attachment/AttachmentsSection", () => ({
  AttachmentsSection: () => <div data-testid="attachments-section" />,
}));
vi.mock("@/components/memory/MemoryVersionsFeed", () => ({
  MemoryVersionsFeed: () => <div data-testid="versions-feed" />,
}));
vi.mock("@/components/memory/CloneMemoryDialog", () => ({
  CloneMemoryDialog: ({ open }: { open: boolean }) => (open ? <div data-testid="clone-dialog" /> : null),
}));
vi.mock("@/components/doc/RichTextEditor", () => ({
  RichTextEditor: () => <div data-testid="rich-text-editor" />,
}));

const memory: Memory = {
  id: "mem-1",
  workspace_id: "ws-1",
  project_id: "project-1",
  kind: "",
  title: "Deploy quirks",
  when_to_use: "when deploying",
  body: "body",
  always_included: false,
  footer: false,
  version: 3,
  created_by: "user-1",
  created_at: "2026-09-16T12:00:00Z",
  updated_by: "user-1",
  updated_at: "2026-09-16T12:00:00Z",
  last_read_at: null,
  state: "published",
  unpublished_changes: false,
  published_version: 1,
};

const renderDetail = async (overrides: Partial<React.ComponentProps<typeof MemoryDetail>> = {}, viewer = asOwner()) => {
  mocks.get.mockImplementation(viewer);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (props: Partial<React.ComponentProps<typeof MemoryDetail>>) => (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/memories/m1"]}>
        <Routes>
          <Route
            path="/memories/:memoryId/:tab?"
            element={<MemoryDetail memory={memory} onSave={vi.fn()} onDelete={vi.fn()} saving={false} {...props} />}
          />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>
  );
  const result = render(tree(overrides));
  // A newer memory arriving, as the live refetch hands it to the page.
  return { ...result, arrive: (next: Memory) => result.rerender(tree({ ...overrides, memory: next })) };
};

beforeEach(() => {
  mocks.get.mockReset();
  mocks.put.mockReset();
  mocks.put.mockResolvedValue({ data: memory });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useMemoryDraftStore.setState({ drafts: {} });
});

describe("MemoryDetail", () => {
  it("publishes the version on screen, and only for someone who may publish", async () => {
    const user = userEvent.setup();
    mocks.post.mockResolvedValue({ data: { ...memory, unpublished_changes: false, published_version: 3 } });
    const waiting = { ...memory, unpublished_changes: true };
    await renderDetail({ memory: waiting });
    await settle();
    expect(screen.getByTestId("memory-publish-state")).toHaveTextContent("agents read version 1");
    await user.click(screen.getByRole("button", { name: "Publish" }));
    expect(mocks.post).toHaveBeenCalledWith("/api/memories/mem-1/publish", { expected_version: 3 });
  });

  it("offers no Publish to a reader", async () => {
    await renderDetail({ memory: { ...memory, unpublished_changes: true } }, asReader());
    await settle();
    expect(screen.queryByRole("button", { name: "Publish" })).toBeNull();
  });

  it("opens the clone dialog from the actions menu for a role with memories:clone", async () => {
    const user = userEvent.setup();
    await renderDetail();
    await user.click(screen.getByRole("button", { name: "Memory actions" }));
    expect(screen.queryByTestId("clone-dialog")).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Clone to…" }));
    expect(await screen.findByTestId("clone-dialog")).toBeInTheDocument();
  });

  it.each([
    { name: "hides", showLocked: false },
    { name: "locks", showLocked: true },
  ])("$name Clone to… and Delete for a reader", async ({ showLocked }) => {
    const user = userEvent.setup();
    await renderDetail({}, asReader({ showLocked, permissions: ["memories:read"] }));
    await screen.findByRole("heading", { name: "Deploy quirks" });
    await settle();
    await user.click(screen.getByRole("button", { name: "Memory actions" }));

    for (const [name, reason] of [
      ["Clone to…", "Your role can't clone memories to another project"],
      ["Delete", "Your role can't delete memories"],
    ] as const) {
      if (!showLocked) expect(screen.queryByRole("button", { name })).not.toBeInTheDocument();
      if (showLocked) {
        const control = await screen.findByRole("button", { name });
        expect(control).toHaveAttribute("aria-disabled", "true");
        expect(control).toHaveAccessibleDescription(reason);
      }
    }
  });

  it("opens a text with a part it doesn't know to read, and says why", async () => {
    await renderDetail({ memory: { ...memory, body: JSON.stringify({ type: "doc", content: [{ type: "callout", attrs: { by: "alice@example.com" }, content: [{ type: "paragraph", content: [{ type: "text", text: "from a newer version" }] }] }] }) } });
    expect(await screen.findByText(/This version of Nexul can't edit this text/)).toBeInTheDocument();
    expect(await screen.findByText("from a newer version")).toBeInTheDocument();
    expect(screen.queryByTestId("rich-text-editor")).not.toBeInTheDocument();
  });

  it("shows the read-only title, folder and when-to-use without memories:write", async () => {
    await renderDetail({}, asReader({ permissions: ["memories:read"] }));
    expect(await screen.findByRole("heading", { name: "Deploy quirks" })).toBeInTheDocument();
    expect(screen.getByText("when deploying")).toBeInTheDocument();
    expect(screen.queryByLabelText("Title")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Folder/ })).not.toBeInTheDocument();
  });

  it("keeps an unsaved edit over a newer version, says who saved it, and saves with the version the edit started from", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn();
    const { arrive } = await renderDetail({ onSave });
    await user.type(await screen.findByLabelText("Title"), " v2");
    arrive({ ...memory, title: "Their title", version: 4, updated_at: new Date().toISOString() });

    expect(screen.getByLabelText("Title")).toHaveValue("Deploy quirks v2");
    expect(await screen.findByText(/saved version 4 just now/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(onSave).toHaveBeenLastCalledWith(expect.objectContaining({ title: "Deploy quirks v2", expected_version: 3 }));
    await user.click(screen.getByRole("button", { name: "Save mine" }));
    // Over the version the notice named, so a save made after it drew is refused rather than overwritten.
    expect(onSave).toHaveBeenLastCalledWith({ title: "Deploy quirks v2", when_to_use: "when deploying", body: "body", expected_version: 4 });
    await user.click(screen.getByRole("button", { name: "Load theirs" }));
    expect(screen.getByLabelText("Title")).toHaveValue("Their title");
    expect(screen.queryByText(/saved version 4/)).not.toBeInTheDocument();
  });

  it("keeps an unsaved edit with its own memory while another is open, and after the page was left", async () => {
    const user = userEvent.setup();
    const { arrive, unmount } = await renderDetail();
    await user.type(await screen.findByLabelText("Title"), " v2");
    arrive({ ...memory, id: "mem-2", title: "Naming" });
    expect(screen.getByLabelText("Title")).toHaveValue("Naming");
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
    unmount();

    await renderDetail();
    expect(await screen.findByLabelText("Title")).toHaveValue("Deploy quirks v2");
  });

  it("follows the next person's save after this one's own was saved", async () => {
    const user = userEvent.setup();
    const { arrive } = await renderDetail();
    await user.type(await screen.findByLabelText("Title"), " v2");
    arrive({ ...memory, title: "Deploy quirks v2", version: 4 });
    arrive({ ...memory, title: "Their title", version: 5 });
    expect(screen.getByLabelText("Title")).toHaveValue("Their title");
    expect(screen.queryByText(/saved version 5/)).not.toBeInTheDocument();
  });

  it("shows a newer version at once when nothing is unsaved", async () => {
    const { arrive } = await renderDetail();
    await screen.findByLabelText("Title");
    arrive({ ...memory, title: "Their title", version: 4 });
    expect(screen.getByLabelText("Title")).toHaveValue("Their title");
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
  });

  it("switches Always included from the record", async () => {
    const user = userEvent.setup();
    await renderDetail();
    await screen.findByLabelText("Title");
    await user.click(screen.getByRole("switch", { name: "Always included" }));
    expect(mocks.put).toHaveBeenCalledWith("/api/memories/mem-1", expect.objectContaining({ always_included: true }));
  });

  it("moves the memory to the footer from its folder menu", async () => {
    const user = userEvent.setup();
    await renderDetail();
    await user.click(await screen.findByRole("button", { name: "Folder: Main" }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Footer/ }));
    expect(mocks.put).toHaveBeenCalledWith("/api/memories/mem-1", expect.objectContaining({ footer: true }));
  });

  it("locks the interview memory on, says why, and counts it against the cap", async () => {
    await renderDetail({ memory: { ...memory, kind: "interview", always_included: true, body: "x".repeat(8001) } });
    expect(await screen.findByText(/can't be switched off/)).toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Folder/ })).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).toHaveTextContent("8,001 / 8,000 characters");
  });

  it("says the decisions log is not sent every turn, and why", async () => {
    await renderDetail({ memory: { ...memory, kind: "decisions_log" } });
    expect(await screen.findByText("Not sent every turn")).toBeInTheDocument();
    expect(screen.getByText(/when an agent needs the why/)).toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
  });
});
