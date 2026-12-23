import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AccessReviewPerson } from "@nexul/client-core/accessReview";

import { AccessReviewFeed } from "@/components/team/AccessReviewFeed";
import type { AccessReviewCredential } from "@/models/AccessReview";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), confirm: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: () => "error" }));
vi.mock("@/hooks/useConfirmationDialog", () => ({ useConfirmationDialog: () => ({ open: mocks.confirm }) }));

const credential = (over: Partial<AccessReviewCredential>): AccessReviewCredential => ({
  kind: "automation_token",
  id: "auto-1",
  name: "Close stale tickets",
  place: "Acme",
  workspace_slug: "acme",
  project_id: "",
  target_id: "auto-1",
  made_by: { id: "u-alice", login: "alice", name: "Alice" },
  created_at: "2026-11-01T00:00:00Z",
  tracks_use: false,
  last_used_at: null,
  stale: false,
  ...over,
});

const page = (items: unknown[]) => ({ items, total: items.length, stale_days: 30, has_more: false, next_offset: items.length });

const person = (over: Partial<AccessReviewPerson>): AccessReviewPerson => ({
  id: "u-bob",
  login: "bob",
  name: "Bob",
  avatar_url: "",
  status: "active",
  created_at: "2026-11-01T00:00:00Z",
  signed_in_at: "2026-12-01T00:00:00Z",
  stale: false,
  roles: [],
  tokens: [],
  ...over,
});

const serve = (owner: boolean, people: AccessReviewPerson[] = []) =>
  mocks.get.mockImplementation(async (url: string) => {
    if (url === "/api/auth/me") return { data: { user: { id: "u-1" }, instance_permissions: ["accounts:read"], instance_owner: owner } };
    if (url === "/api/auth/access-review") return { data: page(people) };
    if (url === "/api/auth/access-review/credentials")
      return {
        data: page([
          credential({ kind: "ci_report_token", id: "p-1", name: "Web", place: "Acme", project_id: "p-1", target_id: "p-1", tracks_use: true, stale: true }),
          credential({}),
          credential({ kind: "integration_token", id: "int-1", name: "Mirror", place: "", workspace_slug: "", target_id: "", tracks_use: true, last_used_at: "2026-11-01T00:00:00Z" }),
          credential({ kind: "calendar_feed", id: "u-alice", name: "", place: "", workspace_slug: "", target_id: "u-alice" }),
        ]),
      };
    if (url === "/api/auth/access-review/sign-offs")
      return { data: page([{ id: "s-1", signed_off_by: { id: "u-alice", login: "alice", name: "Alice Lee" }, signed_off_at: "2026-11-23T10:00:00Z" }]) };
    if (url === "/api/auth/access-review/reminder") return { data: { on: false } };
    throw new Error(`unexpected GET ${url}`);
  });

const renderFeed = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <AccessReviewFeed />
      </MemoryRouter>
    </QueryClientProvider>,
  );

beforeEach(() => {
  mocks.get.mockReset();
  mocks.post.mockReset().mockResolvedValue({});
  mocks.confirm.mockReset();
});

describe("AccessReviewFeed", () => {
  it("shows the Owner every other credential, stale first, each linking to where it is removed in its own workspace", async () => {
    serve(true);
    renderFeed();

    const list = await screen.findByRole("list", { name: "Other credentials" });
    expect(list.querySelector("li")?.getAttribute("data-stale")).toBe("true");
    expect(screen.getByText("Never used")).toBeTruthy();
    expect(screen.getByRole("link", { name: "Open repositories: Web" }).getAttribute("href")).toBe("/acme/projects/p-1/settings/repositories");
    expect(screen.getByRole("link", { name: "Open automation: Close stale tickets" }).getAttribute("href")).toBe("/acme/automations/auto-1");
    expect(screen.getByRole("link", { name: "Open integrations: Mirror" }).getAttribute("href")).toBe("/settings/connectors/integrations");
    expect(screen.getByText("Alice's calendar")).toBeTruthy();
    expect(screen.getByText("Its owner turns it off")).toBeTruthy();
    expect(screen.getAllByText("Use not recorded")).toHaveLength(2);
  });

  it("says what no recorded sign-in means only while someone listed has none", async () => {
    serve(false, [person({})]);
    const { unmount } = renderFeed();
    await screen.findByText("Bob");
    expect(screen.queryByText(/No sign-in recorded/)).toBeNull();
    unmount();

    serve(false, [person({ signed_in_at: null })]);
    renderFeed();
    expect(await screen.findByText(/never signed in, or signed out before/)).toBeTruthy();
    expect(screen.getByText("No sign-in recorded")).toBeTruthy();
  });

  it("signs the review off only once the Owner confirms, and lists it", async () => {
    serve(true);
    renderFeed();
    expect(await screen.findByText("Signed off by Alice Lee")).toBeTruthy();
    expect((await screen.findByRole("switch", { name: "Monthly reminder" })).getAttribute("aria-checked")).toBe("false");
    const reads = () => mocks.get.mock.calls.filter(([url]) => url === "/api/auth/access-review/sign-offs").length;

    mocks.confirm.mockResolvedValueOnce(false);
    await userEvent.click(screen.getByRole("button", { name: "Sign off" }));
    expect(mocks.post).not.toHaveBeenCalled();

    mocks.confirm.mockResolvedValueOnce(true);
    await userEvent.click(screen.getByRole("button", { name: "Sign off" }));
    await waitFor(() => expect(mocks.post).toHaveBeenCalledWith("/api/auth/access-review/sign-offs"));
    await waitFor(() => expect(reads()).toBe(2));
  });

  it("never asks for them for a reviewer who is not the Owner", async () => {
    serve(false);
    renderFeed();

    await screen.findByText("No accounts to review.");
    expect(mocks.get.mock.calls.map(([url]) => url)).not.toContain("/api/auth/access-review/credentials");
    expect(screen.queryByText("Other credentials")).toBeNull();
    expect(screen.queryByRole("button", { name: "Sign off" })).toBeNull();
  });
});
