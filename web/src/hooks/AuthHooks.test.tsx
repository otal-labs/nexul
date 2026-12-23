import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { Room } from "livekit-client";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import {
  useCompleteOwnerWizard,
  useFetchMe,
  useLogout,
  useUpdateSettings,
  authFollower,
} from "@/hooks/AuthHooks";
import { startOver } from "@/lib/startOver";
import type { MeResponse } from "@/models/User";
import { useAccessSetupStore } from "@/stores/accessSetupStore";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import { useDeviceArrivalStore } from "@/stores/deviceArrivalStore";
import { useHiddenThreadStore } from "@/stores/hiddenThreadStore";
import { usePinnedDocStore } from "@/stores/pinnedDocStore";
import { useSessionStore } from "@/stores/sessionStore";
import { useSignInReturnStore } from "@/stores/signInReturnStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useVoiceCallStore } from "@/stores/voiceCallStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { followFrame, isStale, seeded } from "@/test/followFrame";

vi.mock("@/api/client", () => ({
  api: {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    patch: vi.fn(),
    delete: vi.fn(),
  },
  errorMessage: vi.fn(),
}));

vi.mock("@/lib/startOver", () => ({ startOver: vi.fn() }));

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const user = {
  id: "u1",
  provider: "github" as const,
  provider_user_id: "42",
  login: "oscar",
  name: "Oscar",
  avatar_url: "https://avatar/x",
  first_login_done: false,
  created_at: "2026-08-12T12:00:00Z",
};

const me: MeResponse = {
  user,
  needs_owner_wizard: false,
  needs_first_login_wizard: true,
  instance_permissions: [],
  instance_owner: false,
};

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  vi.mocked(toast.error).mockClear();
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
  vi.mocked(api.put).mockReset();
  vi.mocked(api.patch).mockReset();
  vi.mocked(api.delete).mockReset();
  vi.mocked(toast.success).mockClear();
});

describe("useCompleteOwnerWizard", () => {
  it("posts the instance URL, invalidates /me, and leaves the wizard's next step uncovered by a toast", async () => {
    const completed = { ...me, needs_owner_wizard: false, needs_first_login_wizard: false };
    vi.mocked(api.post).mockResolvedValue({ data: completed });
    vi.mocked(api.get).mockResolvedValue({ data: completed });
    const client = seeded([[["getMe"], me]]);
    const { result } = renderHook(() => ({ me: useFetchMe(), wizard: useCompleteOwnerWizard() }), {
      wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    expect(api.get).not.toHaveBeenCalled();
    await result.current.wizard.mutateAsync("https://deploy.example.com");
    expect(api.post).toHaveBeenCalledWith("/api/auth/onboarding/owner", {
      instance_url: "https://deploy.example.com",
    });
    expect(api.get).toHaveBeenCalledWith("/api/auth/me");
    expect(client.getQueryData(["getMe"])).toEqual(completed);
    expect(toast.success).not.toHaveBeenCalled();
  });
});

describe("useCompleteOwnerWizard failure", () => {
  it("toasts a refusal", async () => {
    vi.mocked(api.post).mockRejectedValue(new Error("boom"));
    const { result } = renderHook(() => useCompleteOwnerWizard(), { wrapper });
    await result.current.mutateAsync("https://deploy.example.com").catch(() => {});
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
  });
});

describe("useUpdateSettings", () => {
  it("puts the new instance URL", async () => {
    vi.mocked(api.put).mockResolvedValue({ data: { instance_url: "https://new.example.com", settings_version: 3 } });
    const { result } = renderHook(() => useUpdateSettings(), { wrapper });
    await result.current.mutateAsync("https://new.example.com");
    expect(api.put).toHaveBeenCalledWith("/api/auth/settings", { instance_url: "https://new.example.com" });
  });
});

describe("the auth follower", () => {
  const signedIn = () =>
    seeded([
      [["getMe"], { user: { id: "u-1" }, instance_permissions: [] }],
      [["getSessions"], { sessions: [] }],
    ]);

  it("records only the viewer's own phone as it connects, and refetches the devices list for every session", async () => {
    useDeviceArrivalStore.setState({ arrivals: [] });
    const client = signedIn();
    const connect = (payload: Record<string, string>) => followFrame(authFollower, "session.created", payload, client);
    await connect({ session_id: "s-browser", user_id: "u-1", client: "browser", platform: "Linux", label: "Chrome" });
    await connect({ session_id: "s-other", user_id: "u-2", client: "phone", platform: "Android", label: "Pixel 8" });
    await connect({ session_id: "s-phone", user_id: "u-1", client: "phone", platform: "Android", label: "Pixel 8" });
    expect(useDeviceArrivalStore.getState().arrivals.map((a) => a.id)).toEqual(["s-phone"]);
    expect(isStale(client, ["getSessions"])).toBe(true);
  });

  it("refetches the viewer's own account only when it is their name or picture that changed", async () => {
    const client = signedIn();
    await followFrame(authFollower, "account.profile_updated", { account_id: "u-2" }, client);
    expect(isStale(client, ["getMe"])).toBe(false);
    await followFrame(authFollower, "account.profile_updated", { account_id: "u-1" }, client);
    expect(isStale(client, ["getMe"])).toBe(true);
  });
});

describe("useLogout", () => {
  it("hangs up the call and tells the server while the session can still say so", async () => {
    const order: string[] = [];
    vi.mocked(api.post).mockImplementation(async (url) => {
      order.push(url);
      return { data: {} };
    });
    vi.mocked(api.delete).mockImplementation(async (url) => {
      order.push(url);
      return { data: {} };
    });
    const disconnect = vi.fn();
    useVoiceCallStore.setState({ activeConversationId: "c-1", status: "connected", room: { disconnect } as unknown as Room, micEnabled: true });
    useSessionStore.getState().login("tok-alice");
    const { result } = renderHook(() => useLogout(), { wrapper });

    act(() => result.current.mutate());

    await waitFor(() => expect(useSessionStore.getState().isLoggedIn).toBe(false));
    expect(disconnect).toHaveBeenCalledTimes(1);
    expect(useVoiceCallStore.getState()).toMatchObject({ room: null, status: "idle", micEnabled: false });
    expect(order).toEqual(["/api/voice/c-1/leave", "/api/auth/sessions/current"]);
  });

  it("leaves none of the account's stored state for the next sign-in and starts the page over, even when the session delete fails", async () => {
    vi.mocked(api.delete).mockRejectedValue(new Error("offline"));
    const client = new QueryClient();
    client.setQueryData(["getWorkspaces"], [{ id: "ws-1", slug: "acme", name: "Acme" }]);
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
    useWorkspaceStore.getState().selectProject("p-1");
    useHiddenThreadStore.getState().toggleHidden("ws-1", "thread-1");
    usePinnedDocStore.getState().togglePin("ws-1", "doc-1");
    sessionStorage.setItem("board-filters", JSON.stringify({ state: { picked: { "p-1": { view: "", filters: { search: "payroll" } } } }, version: 0 }));
    useAccessSetupStore.getState().markRedirected("ws-1");
    useSignInReturnStore.getState().keep("/oauth/authorize?client_id=app-1");
    useSessionStore.getState().login("tok-alice");
    const { result } = renderHook(() => useLogout(), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });

    act(() => result.current.mutate());

    await waitFor(() => expect(useSessionStore.getState().isLoggedIn).toBe(false));
    expect(client.getQueryCache().getAll()).toEqual([]);
    expect(useWorkspaceStore.getState()).toMatchObject({ selectedWorkspaceId: "", selectedWorkspaceSlug: "", selectedProjectId: "" });
    expect(localStorage.getItem("workspace")).toBeNull();
    expect(useHiddenThreadStore.getState().hidden).toEqual({});
    expect(usePinnedDocStore.getState().pinned).toEqual({});
    expect(sessionStorage.getItem("board-filters")).not.toContain("payroll");
    expect(useAccessSetupStore.getState().redirected).toEqual([]);
    expect(sessionStorage.getItem("sign-in-return")).not.toContain("app-1");
    expect(startOver).toHaveBeenCalledWith("/");
  });
});

describe("useFetchMe and chat drafts", () => {
  const readMeAs = async (id: string) => {
    vi.mocked(api.get).mockResolvedValue({ data: { ...me, user: { ...user, id } } });
    const { result } = renderHook(() => useFetchMe(), { wrapper });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
  };

  beforeEach(() => {
    useChatDraftStore.setState({ drafts: {}, agentComputers: {}, owner: "" });
    useViewAsStore.setState({ target: null });
  });

  it("keeps a signed-out account's drafts for its own next sign-in and shows another account none of them", async () => {
    await readMeAs("alice");
    useChatDraftStore.getState().setDraft("c-1", "half a thought");
    useChatDraftStore.getState().setAgentComputer("c-1", "laptop");

    await readMeAs("alice");
    expect(useChatDraftStore.getState().drafts).toEqual({ "c-1": "half a thought" });

    await readMeAs("bob");
    expect(useChatDraftStore.getState()).toMatchObject({ drafts: {}, agentComputers: {}, owner: "bob" });
  });

  it("keeps the drafts while viewing as someone, whose id the read answers with", async () => {
    await readMeAs("alice");
    useChatDraftStore.getState().setDraft("c-1", "half a thought");
    useViewAsStore.setState({ target: { userId: "bob", workspaceId: "ws-1", workspaceName: "Acme", name: "Bob", avatarUrl: "" } });

    await readMeAs("bob");
    expect(useChatDraftStore.getState()).toMatchObject({ drafts: { "c-1": "half a thought" }, owner: "alice" });
  });
});
