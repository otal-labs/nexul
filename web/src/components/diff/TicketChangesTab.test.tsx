import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketChangesTab } from "@/components/diff/TicketChangesTab";
import { diffFollower } from "@/hooks/DiffHooks";
import { lineDraftKey, setLineDraft } from "@/hooks/LineDraftHooks";
import type { PRLink } from "@/models/Ticket";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followFrame } from "@/test/followFrame";
import { makeTicket } from "@/test/makeTicket";
import { pickOption } from "@/test/pickOption";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn() }, errorMessage: (e: Error) => e.message }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const HEAD = "abc1234def";
const pr: PRLink = { owner: "acme", repo: "app", number: 7, title: "Rename it", sha: HEAD, state: "open" };
const file = { path: "web/app.ts", status: "modified", additions: 1, deletions: 1, patch: "@@ -1,2 +1,2 @@\n const a = 1;\n-old();\n+<img src=x onerror=alert(1)>\u202e" };
const comment = (id: string, body: string, line: Record<string, unknown>) => ({
  id, conversation_id: "c-1", author_id: "u-1", author_kind: "user", body, mentions: null, created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z",
  diff_line: { repo: "Acme/App", number: 7, path: "web/app.ts", side: "new", line: 1, commit: HEAD, ...line },
});

const answer = (diff: unknown, comments: unknown[] = []) =>
  vi.mocked(api.get).mockImplementation(
    withOwner((url: string) => {
      if (/^\/api\/repos\/acme\/app\/prs\/[78]\/diff$/.test(url)) return diff instanceof Error ? Promise.reject(diff) : Promise.resolve({ data: diff });
      if (url === "/api/chat/tickets/t-1/line-comments") return Promise.resolve({ data: { conversation_id: "c-1", comments } });
      return Promise.resolve({ data: [] });
    }),
  );

const renderTab = (client = testClient(), prs = [pr]) =>
  renderWithClient(
    <TicketChangesTab ticket={makeTicket({ id: "t-1", project_id: "p-1" })} workspaceId="ws-1" prs={prs} />,
    client,
  );

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  localStorage.clear();
  useChatDraftStore.setState(useChatDraftStore.getInitialState());
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
});

describe("TicketChangesTab", () => {
  it("shows why the git host or Nexul refused the diff", async () => {
    answer(new Error("repos:read required"));
    renderTab();
    expect(await screen.findByText("repos:read required")).toBeInTheDocument();
  });

  it("shows markup and hidden characters as text, never as a page", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const { container } = renderTab();
    expect(await screen.findByText("<img src=x onerror=alert(1)>‹U+202E›")).toBeInTheDocument();
    expect(container.querySelector("img[src='x']")).toBeNull();
  });

  it("says what a cut diff leaves out and links to the pull request", async () => {
    answer({ head_sha: HEAD, cut: true, files: [{ ...file, patch: "", cut: true }] });
    renderTab();
    expect(await screen.findByText("Part of this diff is not shown")).toBeInTheDocument();
    expect(screen.getByText(/Not shown here/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Read all of it on GitHub" })).toHaveAttribute("href", "https://github.com/acme/app/pull/7/files");
  });

  it("puts a comment under its line, and one from an older commit apart with its commit", async () => {
    answer({ head_sha: HEAD, files: [file] }, [
      comment("m-1", "Why remove it?", { side: "old", line: 2 }),
      comment("m-2", "From before", { commit: "0ff1ce0" }),
      comment("m-3", "Another pull request", { number: 8 }),
    ]);
    renderTab();
    const card = await screen.findByRole("region", { name: "web/app.ts" });
    expect(await within(card).findByText("Why remove it?")).toBeInTheDocument();
    expect(within(card).queryByText("From before")).not.toBeInTheDocument();
    expect(screen.getByText("From before")).toBeInTheDocument();
    expect(screen.getByText("0ff1ce0")).toBeInTheDocument();
    expect(screen.queryByText("Another pull request")).not.toBeInTheDocument();
  });

  const NEXT = "fed9876cba";
  const other = { path: "web/other.ts", status: "added", additions: 1001, deletions: 0, patch: `@@ -0,0 +1,1001 @@\n${"+x\n".repeat(1000)}+last line` };

  it("keeps a half-written comment and its diff through a push, and lists it apart after a reload that took its line out, with the open files still open", async () => {
    answer({ head_sha: HEAD, files: [file, other] });
    const user = userEvent.setup();
    const client = testClient();
    renderTab(client);
    await user.click(await screen.findByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");
    await user.click(screen.getByRole("button", { name: /web\/other.ts/ }));

    answer({ head_sha: NEXT, files: [{ ...file, patch: "@@ -1 +1 @@\n+pushed();" }, other] });
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1", head_sha: NEXT }, client);
    expect(await screen.findByText("New commit")).toBeInTheDocument();
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");
    expect(screen.queryByText("pushed();")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Reload" }));
    expect(await screen.findByText("pushed();")).toBeInTheDocument();
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
    expect(screen.getByText("last line")).toBeInTheDocument();
    expect(screen.getByText(/Not posted/)).toHaveTextContent("Not posted: web/app.ts:2, on older commit abc1234");
    expect(screen.getByText("Half a thou")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Discard" }));
    expect(screen.queryByText("Half a thou")).not.toBeInTheDocument();
  });

  it("has a half-written comment again after a look at another pull request", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    renderTab(testClient(), [{ ...pr, number: 8, state: "closed" }, pr]);
    await user.click(await screen.findByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");

    await pickOption(user, "Pull request", "acme/app#8");
    await screen.findByText("const a = 1;");
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
    await pickOption(user, "Pull request", "acme/app#7");
    expect(await screen.findByLabelText("Your comment on line 2")).toHaveValue("Half a thou");
  });

  const writeHalf = async (user: ReturnType<typeof userEvent.setup>, line = "Comment on line 2, removed") => {
    await user.click(await screen.findByRole("button", { name: line }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");
  };

  it("keeps a half-written comment while somebody else's comment redraws its file", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    const client = testClient();
    renderTab(client);
    await writeHalf(user);
    answer({ head_sha: HEAD, files: [file] }, [comment("m-1", "Looks fine", { line: 1 })]);
    await act(() => client.invalidateQueries());
    expect(await screen.findByText("Looks fine")).toBeInTheDocument();
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");
  });

  it("has a half-written comment again after the tab or the ticket was closed", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    const { unmount } = renderTab();
    await writeHalf(user);
    unmount();
    renderTab();
    const text = await screen.findByLabelText("Your comment on line 2");
    expect(text).toHaveValue("Half a thou");
    expect(screen.queryByText(/older commit/)).not.toBeInTheDocument();
    await user.clear(text);
    await user.type(text, "Another");
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Another");
  });

  it("opens a file too long to open by itself when it holds a half-written comment", async () => {
    answer({ head_sha: HEAD, files: [other] });
    setLineDraft(lineDraftKey(pr, { path: other.path, side: "new", line: 1001 }), { path: other.path, side: "new", line: 1001, text: "Half a thou", commit: HEAD });
    renderTab();
    expect(await screen.findByText("last line")).toBeVisible();
    expect(await screen.findByLabelText("Your comment on line 1001")).toHaveValue("Half a thou");
  });

  it("says that a comment was written on an older commit, and posts it on the line of the one shown", async () => {
    answer({ head_sha: HEAD, files: [file] });
    vi.mocked(api.post).mockResolvedValue({ data: { id: "c-1" } });
    const user = userEvent.setup();
    const { unmount } = renderTab();
    await writeHalf(user);
    unmount();
    answer({ head_sha: NEXT, files: [file] });
    renderTab();
    expect(await screen.findByText(/Written on older commit/)).toHaveTextContent("Written on older commit abc1234");
    await user.click(screen.getByRole("button", { name: "Comment" }));
    expect(api.post).toHaveBeenLastCalledWith("/api/chat/conversations/c-1/messages", expect.objectContaining({ body: "Half a thou", diff_line: expect.objectContaining({ commit: NEXT, line: 2 }) }));
  });

  it.each(["Cancel", "Comment"])("%s leaves no comment to find again", async (button) => {
    answer({ head_sha: HEAD, files: [file] });
    vi.mocked(api.post).mockResolvedValue({ data: { id: "c-1" } });
    const user = userEvent.setup();
    const { unmount } = renderTab();
    await writeHalf(user);
    await user.click(screen.getByRole("button", { name: button }));
    await waitFor(() => expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument());
    unmount();
    renderTab();
    await screen.findByText("const a = 1;");
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
  });

  it("keeps the text of a comment the server refused, and drops it once posted after the tab was left", async () => {
    answer({ head_sha: HEAD, files: [file] });
    vi.mocked(api.post).mockRejectedValueOnce(new Error("refused"));
    const user = userEvent.setup();
    const { unmount } = renderTab();
    await writeHalf(user);
    await user.click(screen.getByRole("button", { name: "Comment" }));
    expect(await screen.findByRole("button", { name: "Comment" })).toBeEnabled();
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");

    let post!: (value: unknown) => void;
    vi.mocked(api.post).mockReturnValueOnce(new Promise((resolve) => (post = resolve))).mockResolvedValue({ data: comment("m-9", "Half a thou", {}) });
    await user.click(screen.getByRole("button", { name: "Comment" }));
    unmount();
    await act(async () => post({ data: { id: "c-1" } }));
    await waitFor(() => expect(useChatDraftStore.getState().drafts).toEqual({}));
  });

  it("never shows one account's half-written comment to the next", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    useChatDraftStore.getState().claim("u-alice");
    const { unmount } = renderTab();
    await writeHalf(user);
    unmount();
    useChatDraftStore.getState().claim("u-bob");
    renderTab();
    await screen.findByText("const a = 1;");
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
    expect(localStorage.getItem("chat-drafts")).not.toContain("Half a thou");
  });

  it("opens the files after one too long to open by itself", async () => {
    answer({ head_sha: HEAD, files: [other, file] });
    renderTab();
    expect(await screen.findByText("const a = 1;")).toBeInTheDocument();
    expect(screen.queryByText("last line")).not.toBeInTheDocument();
  });

  it("follows a push at once when nobody is writing", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const client = testClient();
    renderTab(client);
    await screen.findByText("const a = 1;");
    answer({ head_sha: NEXT, files: [{ ...file, patch: "@@ -1 +1 @@\n+pushed();" }] });
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1", head_sha: NEXT }, client);
    expect(await screen.findByText("pushed();")).toBeInTheDocument();
    expect(screen.queryByText("New commit")).not.toBeInTheDocument();
  });

  it("keeps the text when its file is folded, or another line is commented on", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    renderTab();
    await user.click(await screen.findByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");
    await user.click(screen.getByRole("button", { name: "Comment on line 1" }));
    await user.click(screen.getByRole("button", { name: /web\/app.ts/ }));
    await user.click(screen.getByRole("button", { name: /web\/app.ts/ }));
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");
  });

  it("hands the keyboard back to the line when its comment is put away", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    renderTab();
    const line = await screen.findByRole("button", { name: "Comment on line 2, removed" });
    line.focus();
    await user.keyboard("{Enter}");
    expect(screen.getByLabelText("Your comment on line 2")).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
    expect(line).toHaveFocus();
  });

  it.each([
    ["Comment", "Put it back"],
    ["Send to agent", "@Agent Put it back"],
  ])("%s posts the line it is on to the ticket's thread", async (button, body) => {
    answer({ head_sha: HEAD, files: [file] });
    vi.mocked(api.post).mockImplementation(async (url: string) => ({ data: url.endsWith("/thread") ? { id: "c-1" } : comment("m-9", body, { side: "old", line: 2 }) }));
    const user = userEvent.setup();
    renderTab();

    await user.click(await screen.findByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Put it back");
    await user.click(screen.getByRole("button", { name: button }));

    expect(api.post).toHaveBeenLastCalledWith("/api/chat/conversations/c-1/messages", {
      body, diff_line: { repo: "acme/app", number: 7, commit: HEAD, path: "web/app.ts", side: "old", line: 2 },
    });
    expect(await screen.findByText(/Put it back/)).toBeInTheDocument();
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
  });
});
