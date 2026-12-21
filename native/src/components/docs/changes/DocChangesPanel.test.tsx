import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { DocChangeRequest, DocChangeRequests } from "@nexul/client-core/docChanges";
import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocChangesPanel } from "@/components/docs/changes/DocChangesPanel";
import { haptics } from "@/lib/haptics";
import type { Doc } from "@/models/Doc";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));
jest.mock("@/lib/haptics", () => ({ haptics: { success: jest.fn(), warning: jest.fn() } }));

const doc = { id: "d-1", project_id: "p-1", title: "Runbook", body: "" } as Doc;
const current = "# Runbook\nWhen the site is down:\nRestart the web service.\nCheck the logs.";
const request = (id: string, more: Partial<DocChangeRequest> = {}): DocChangeRequest => ({
  id, doc_id: "d-1", base_version: 3, state: "open", proposed_by: "u-2", proposed_via: "Update doc", proposed_at: new Date().toISOString(),
  after: "# Runbook\nWhen the site is down:\n**Drain** the web service first.\nCheck the logs.", ...more,
});

const later = <T,>(value: T) => new Promise<T>((resolve) => setTimeout(() => resolve(value), 50));

let me: MyWorkspaceInfo;
let changes: DocChangeRequests;

const renderPanel = () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocChangesPanel doc={doc} />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  me = { role_name: "Member", permissions: ["docs:read", "docs:write"], show_locked_actions: false };
  changes = { open: 1, can_decide: true, current, items: [request("cr-1")] };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(haptics.success).mockClear();
  jest.mocked(haptics.warning).mockClear();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    // The role and the names land after the requests, as under load, so a test must wait for the named, permitted buttons.
    if (url === "/api/workspaces/ws-1/me") return later(me);
    if (url === "/api/workspaces/ws-1/people") return later({ people: [{ user_id: "u-2", login: "alice", display_name: "Alice", avatar_url: "" }] });
    if (url === "/api/docs/d-1/change-requests") return changes;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DocChangesPanel", () => {
  test("a refused accept shows the server's reason and keeps the request", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(409, { message: "the doc changed since this was proposed" }, "POST failed: 409"));
    await renderPanel();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Accept the change from Alice" }));

    expect(await screen.findByText(/the doc changed since this was proposed/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Accept the change from Alice" })).toBeTruthy();
    expect(haptics.success).not.toHaveBeenCalled();
  });

  test("a stale request says why and can only be declined", async () => {
    changes = { ...changes, items: [request("cr-1", { stale: "Its text is no longer in the doc" })] };
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderPanel();

    expect(await screen.findByText(/Its text is no longer in the doc/)).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Accept the change from Alice" })).toBeDisabled();
    await userEvent.setup().press(screen.getByRole("button", { name: "Decline the change from Alice" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/d-1/change-requests/cr-1/decline");
    await waitFor(() => expect(haptics.warning).toHaveBeenCalledTimes(1));
  });

  test("shows the proposal as plain lines against the live text, and Accept sends it and clears it", async () => {
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderPanel();

    expect(await screen.findByLabelText("Added: **Drain** the web service first.")).toBeTruthy();
    expect(screen.getByLabelText("Removed: Restart the web service.")).toBeTruthy();
    expect(screen.getByText("1 unchanged line")).toBeTruthy();
    const accept = await screen.findByRole("button", { name: "Accept the change from Alice" });
    changes = { ...changes, open: 0, items: [] };
    await userEvent.setup().press(accept);

    expect(api.post).toHaveBeenCalledWith("/api/docs/d-1/change-requests/cr-1/accept");
    await waitFor(() => expect(screen.queryByLabelText("Change from Alice")).toBeNull());
    expect(haptics.success).toHaveBeenCalledTimes(1);
  });

  test("someone who can't review sees how many wait and who reviews them, with nothing to decide", async () => {
    changes = { open: 2, can_decide: false, items: [] };
    await renderPanel();

    expect(await screen.findByText(/2 changes wait for review/)).toBeTruthy();
    expect(screen.getByText("Someone who can edit this doc reviews them here.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Accept|Decline/ })).toBeNull();
  });
});
