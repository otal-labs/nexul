import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { MyWorkspaceInfo } from "@nexul/client-core/permissions";
import type { DocShareLink } from "@nexul/client-core/docSharing";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { DocShareSheet } from "@/components/docs/share/DocShareSheet";
import { dispatch } from "@/hooks/useLiveEvents";
import { useSessionStore } from "@/stores/sessionStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

jest.mock("@/api/client", () => ({ api: { get: jest.fn(), post: jest.fn() } }));

const mockCopy = jest.fn((_text: string) => Promise.resolve(true));
jest.mock("expo-clipboard", () => ({ setStringAsync: (text: string) => mockCopy(text) }));

jest.mock("expo-router", () => ({
  useLocalSearchParams: () => ({ docId: "doc-1", projectId: "p-1" }),
}));

const link: DocShareLink = { id: "l-1", doc_id: "doc-1", created_by: "u-1", created_at: "2026-12-01T10:00:00Z", expires_at: "2026-12-31T10:00:00Z", last_used_on: "" };
let links: DocShareLink[] = [];
let permissions: string[] = [];

let client: QueryClient;

const renderSheet = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <DocShareSheet />
    </QueryClientProvider>,
  );
};

beforeEach(() => {
  links = [link];
  permissions = ["docs:read", "docs:publish"];
  mockCopy.mockClear();
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  useSessionStore.setState({ host: "https://nexul.example.com" });
  jest.mocked(api.post).mockReset();
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === "/api/workspaces") return [{ id: "ws-1", name: "Acme" }];
    if (url === "/api/workspaces/ws-1/me") return { role_name: "Member", permissions, show_locked_actions: false } satisfies MyWorkspaceInfo;
    if (url === "/api/workspaces/ws-1/people") return { people: [{ user_id: "u-1", login: "alice", display_name: "Alice" }] };
    if (url === "/api/docs/doc-1") return { id: "doc-1", project_id: "p-1", title: "Runbook", body: "", archived: false };
    if (url === "/api/docs/doc-1/share-links") return links;
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("DocShareSheet", () => {
  test("a refused link shows the server's reason and no address", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "create a share link in the web or phone app, signed in as yourself" }, "POST failed: 403"));
    await renderSheet();

    await userEvent.setup().press(await screen.findByRole("button", { name: "Create link" }));

    expect(await screen.findByText(/create a share link in the web or phone app/)).toBeTruthy();
    expect(screen.queryByText(/Copy this link now/)).toBeNull();
  });

  test("a refused revoke keeps the link and says why", async () => {
    jest.mocked(api.post).mockRejectedValue(new ApiError(403, { message: "you can't publish docs in this project" }, "POST failed: 403"));
    await renderSheet();
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Revoke" }));
    await user.press(screen.getByRole("button", { name: "Revoke link" }));

    expect(await screen.findByText(/you can't publish docs in this project/)).toBeTruthy();
    expect(screen.getByText(/Made by Alice/)).toBeTruthy();
  });

  test("creates a link for the picked days and shows its address once, whole on this instance, to copy", async () => {
    jest.mocked(api.post).mockResolvedValue({ ...link, id: "l-2", url: "/pub/share/abc123" });
    await renderSheet();
    const user = userEvent.setup();

    await user.press(await screen.findByLabelText("1 day"));
    await user.press(screen.getByRole("button", { name: "Create link" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/doc-1/share-links", { expires_in_days: 1 });
    expect(await screen.findByText("https://nexul.example.com/pub/share/abc123")).toBeTruthy();
    await user.press(screen.getByRole("button", { name: "Copy" }));
    expect(mockCopy).toHaveBeenCalledWith("https://nexul.example.com/pub/share/abc123");
  });

  test("Revoke asks first, then the link leaves the list before the refetch answers", async () => {
    jest.mocked(api.post).mockResolvedValue(undefined);
    await renderSheet();
    const list = jest.mocked(api.get).getMockImplementation()!;
    jest.mocked(api.get).mockImplementation((url: string) => (url === "/api/docs/doc-1/share-links" ? new Promise(() => {}) : list(url)));
    const user = userEvent.setup();

    await user.press(await screen.findByRole("button", { name: "Revoke" }));
    expect(api.post).not.toHaveBeenCalled();
    await user.press(screen.getByRole("button", { name: "Revoke link" }));

    expect(api.post).toHaveBeenCalledWith("/api/docs/doc-1/share-links/l-1/revoke");
    expect(await screen.findByText("No live links.")).toBeTruthy();
  });

  test("a link revoked elsewhere leaves the list when its frame lands", async () => {
    await renderSheet();
    expect(await screen.findByText(/Made by Alice/)).toBeTruthy();
    links = [];

    await act(async () => dispatch(client)({ topic: "doc.share_link.revoked", type: "event", payload: { link: { doc_id: "doc-1", id: "l-1" } } }));

    expect(await screen.findByText("No live links.")).toBeTruthy();
  });

  test("a reader without docs:publish sees the links but can neither make nor revoke one", async () => {
    permissions = ["docs:read"];
    await renderSheet();

    expect(await screen.findByText(/Made by Alice/)).toBeTruthy();
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/workspaces/ws-1/me"));
    await act(async () => {});
    expect(screen.queryByRole("button", { name: "Create link" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Revoke" })).toBeNull();
  });
});
