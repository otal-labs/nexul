import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { AutomationVersionReview } from "@/components/automation/AutomationVersionReview";
import { getMeKey } from "@/hooks/AuthHooks";
import { getMyRoleKey } from "@/hooks/WorkspaceHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const bodies: Record<number, string> = {
  3: "a := 1\nb := 3\nreturn a\n",
  2: "a := 1\nb := 2\nreturn a\n",
  1: "a := 1\nreturn a\n",
};

const summary = (version: number, status: "active" | "pending" | "inactive", name: string) => ({
  id: `v${version}`,
  version,
  created_at: `2026-10-0${version}T10:00:00Z`,
  name,
  editor_ids: ["u-1"],
  via: "",
  current: status === "active",
  status,
  words_added: null,
  words_removed: null,
  restored_from: null,
});

const threeVersions = [summary(3, "pending", "tighten the retry"), summary(2, "active", ""), summary(1, "inactive", "first cut")];
let versions = threeVersions;
let bundled: number[] = [];

const renderReview = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData([getMeKey], { user: { name: "Alice" }, needs_owner_wizard: false, needs_first_login_wizard: false });
  client.setQueryData([getMyRoleKey, "ws-1"], { role_name: "Member", permissions: ["automations:read", "automations:write"] });
  render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <AutomationVersionReview automationId="a1" />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  versions = threeVersions;
  bundled = [];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.get).mockImplementation(async (url: string) => {
    if (url === "/api/automations/a1/history") return { data: { versions, changes: [] } };
    if (url === "/api/workspaces/ws-1/me") return { data: { role_name: "Member", permissions: ["automations:read", "automations:write"] } };
    if (url === "/api/permissions/explain") return { data: { effective: [] } };
    if (url === "/api/workspaces/ws-1/people") return { data: { people: [{ user_id: "u-1", login: "alice", display_name: "Alice Moreau", avatar_url: "" }] } };
    const version = Number(url.split("/").at(-1));
    return { data: { version, body: bodies[version], ...(bundled.includes(version) && { bundled: true }) } };
  });
  vi.mocked(api.post).mockResolvedValue({ data: {} });
});

describe("AutomationVersionReview", () => {
  it("opens on the pending version, marks its changed line against the one before it, and merges it", async () => {
    const user = userEvent.setup();
    renderReview();

    const change = await screen.findByRole("group", { name: /^Change 1 of 1/ });
    expect(change).toHaveTextContent("b :=");
    expect(within(change).getByText("3", { selector: "ins" })).toBeInTheDocument();
    expect(within(change).getByText("2", { selector: "del" })).toBeInTheDocument();
    expect(screen.getByText("Pending")).toBeInTheDocument();
    expect(screen.getByText("Current")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "#3 pending" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Merge #3" }));

    expect(api.post).toHaveBeenCalledWith("/api/automations/a1/versions/v3/merge");
  });

  it("offers no action on the active version", async () => {
    const user = userEvent.setup();
    renderReview();
    await screen.findByRole("group", { name: /^Change 1 of 1/ });

    await user.click(screen.getByRole("button", { name: /current version/ }));

    expect(await screen.findByRole("heading", { name: "#2 active" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Merge|Roll back/ })).not.toBeInTheDocument();
  });

  it("rolls back to an older version only after confirming", async () => {
    const user = userEvent.setup();
    renderReview();
    await screen.findByRole("group", { name: /^Change 1 of 1/ });

    await user.click(screen.getByRole("button", { name: /first cut/ }));
    await user.click(await screen.findByRole("button", { name: "Roll back to #1" }));
    await user.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(api.post).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Roll back to #1" }));
    await user.click(await screen.findByRole("button", { name: "Confirm" }));

    expect(api.post).toHaveBeenCalledWith("/api/automations/a1/versions/v1/rollback");
  });

  it("compares the pending version with the active one, not with a newer version rolled back from", async () => {
    versions = [summary(3, "pending", ""), summary(2, "inactive", ""), summary(1, "active", "")];
    renderReview();

    const change = await screen.findByRole("group", { name: /^Change 1 of 1/ });
    expect(change).toHaveTextContent("b := 3");
    expect(change.querySelector("del")).toBeNull();
  });

  it("opens on the active version after a rollback, when nothing is pending", async () => {
    versions = [summary(2, "inactive", ""), summary(1, "active", "")];
    renderReview();

    expect(await screen.findByRole("heading", { name: "#1 active" })).toBeInTheDocument();
  });

  it("shows the whole pending file when only it kept a source, rather than diff a source against a bundle", async () => {
    bundled = [2];
    renderReview();

    expect(await screen.findByText("Whole file, no diff")).toBeInTheDocument();
    expect(screen.getByText("b := 3")).toBeInTheDocument();
    expect(screen.queryByRole("group", { name: /^Change/ })).not.toBeInTheDocument();
  });

  it("opens on the first change without scrolling the page around the panel", async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    renderReview();

    await screen.findByRole("group", { name: /^Change 1 of 1/ });
    expect(scrollIntoView).not.toHaveBeenCalled();
  });
});
