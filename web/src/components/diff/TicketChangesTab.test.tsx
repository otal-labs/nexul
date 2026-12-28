import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketChangesTab } from "@/components/diff/TicketChangesTab";
import { diffFollower } from "@/hooks/DiffHooks";
import type { PRLink } from "@/models/Ticket";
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
      if (url === "/api/repos/acme/app/prs/7/diff") return diff instanceof Error ? Promise.reject(diff) : Promise.resolve({ data: diff });
      if (url === "/api/chat/tickets/t-1/line-comments") return Promise.resolve({ data: { conversation_id: "c-1", comments } });
      return Promise.resolve({ data: [] });
    }),
  );

const renderTab = (client = testClient(), prs = [pr]) =>
  renderWithClient(
    <>
      <ContextAwareConfirmation.ConfirmationRoot />
      <TicketChangesTab ticket={makeTicket({ id: "t-1", project_id: "p-1" })} workspaceId="ws-1" prs={prs} />
    </>,
    client,
  );

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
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

  it("keeps a half-written comment and its diff through a push, and reloads when asked, with the open files still open", async () => {
    answer({ head_sha: HEAD, files: [file, other] });
    const user = userEvent.setup();
    const client = testClient();
    renderTab(client);
    await user.click(await screen.findByRole("button", { name: /web\/other.ts/ }));
    await user.click(screen.getByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");

    answer({ head_sha: NEXT, files: [{ ...file, patch: "@@ -1 +1 @@\n+pushed();" }, other] });
    await followFrame(diffFollower, "ticket.evidence_changed", { ticket_id: "t-1", head_sha: NEXT }, client);
    expect(await screen.findByText("New commit")).toBeInTheDocument();
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");
    expect(screen.queryByText("pushed();")).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Reload" }));
    await user.click(await screen.findByRole("button", { name: "Drop and reload" }));
    expect(await screen.findByText("pushed();")).toBeInTheDocument();
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
    expect(screen.getByText("last line")).toBeInTheDocument();
  });

  it("asks before another pull request takes a half-written comment away", async () => {
    answer({ head_sha: HEAD, files: [file] });
    const user = userEvent.setup();
    renderTab(testClient(), [{ ...pr, number: 8, state: "closed" }, pr]);
    await user.click(await screen.findByRole("button", { name: "Comment on line 2, removed" }));
    await user.type(screen.getByLabelText("Your comment on line 2"), "Half a thou");

    await pickOption(user, "Pull request", "acme/app#8");
    await user.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(screen.getByLabelText("Your comment on line 2")).toHaveValue("Half a thou");

    await pickOption(user, "Pull request", "acme/app#8");
    await user.click(await screen.findByRole("button", { name: "Drop and switch" }));
    expect(screen.getByRole("combobox", { name: "Pull request" })).toHaveTextContent("acme/app#8");
    expect(screen.queryByLabelText("Your comment on line 2")).not.toBeInTheDocument();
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
