import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { DocsMirror } from "@nexul/client-core/docsMirror";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocsMirrorSection } from "@/components/project/DocsMirrorSection";
import { dispatch } from "@/hooks/useLiveEvents";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const working: DocsMirror = { project_id: "p-1", repository: "acme/shop", path: "docs/nexul", branch: "nexul-docs", enabled: true, pushed_at: "2026-12-20T10:00:00Z", pushed_docs: 3, error: "" };
let mirror: DocsMirror | null;
let permissions: string[];
let client: QueryClient;

const mirrorReads = (projectId: string) => jest.mocked(api.get).mock.calls.filter(([url]) => url === `/api/docs/mirror?project_id=${projectId}`).length;

const renderSection = async () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <DocsMirrorSection projectId="p-1" />
    </QueryClientProvider>,
  );
};

const roleLoaded = async () => {
  await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
  await act(async () => {});
};

beforeEach(() => {
  mirror = working;
  permissions = ["docs:read", "docs:publish"];
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Owner", permissions, show_locked_actions: false } satisfies MyWorkspaceInfo;
    if (url.startsWith("/api/docs/mirror?")) return { mirror };
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DocsMirrorSection", () => {
  test("a refused Push now says why", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "push docs in the web app or the phone app, signed in as yourself" }, "POST failed: 403"));
    await renderSection();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Push now" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/mirror/sync", { project_id: "p-1" });
    expect(await screen.findByText(/signed in as yourself/)).toBeTruthy();
    expect(screen.queryByText("Pushing docs now.")).toBeNull();
  });

  test("a failed push frame refetches only the project it names, and the card says why", async () => {
    await renderSection();
    expect(await screen.findByText("acme/shop")).toBeTruthy();
    const before = mirrorReads("p-1");

    mirror = { ...working, error: "the branch is protected" };
    await act(async () => dispatch(client)({ topic: "doc.mirror.push_failed", payload: { project_id: "p-2" } } as never));
    expect(mirrorReads("p-1")).toBe(before);

    await act(async () => dispatch(client)({ topic: "doc.mirror.push_failed", payload: { project_id: "p-1" } } as never));
    expect(await screen.findByText("Last push failed: the branch is protected")).toBeTruthy();
  });

  test("a project without a mirror says so, and a mirror that is off offers no push", async () => {
    mirror = null;
    await renderSection();
    expect(await screen.findByText("Not set up.")).toBeTruthy();

    mirror = { ...working, enabled: false };
    await act(async () => client.invalidateQueries());
    expect(await screen.findByText("Off")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Push now" })).toBeNull();
  });

  test("a docs reader without docs:publish sees the mirror but can't push it", async () => {
    permissions = ["docs:read"];
    await renderSection();

    expect(await screen.findByText("acme/shop")).toBeTruthy();
    await roleLoaded();
    expect(screen.queryByRole("button", { name: "Push now" })).toBeNull();
  });
});
