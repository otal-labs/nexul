import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router";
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
import type { MeResponse } from "@/models/User";
import { useDeviceArrivalStore } from "@/stores/deviceArrivalStore";
import { useSessionStore } from "@/stores/sessionStore";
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

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const user = {
  id: "u1",
  provider: "github" as const,
  provider_user_id: "42",
  login: "onik97",
  name: "Onik",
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
  it("leaves none of the account's reads or workspace for the next sign-in in the tab, even when the session delete fails", async () => {
    vi.mocked(api.delete).mockRejectedValue(new Error("offline"));
    const client = new QueryClient();
    client.setQueryData(["getWorkspaces"], [{ id: "ws-1", slug: "acme", name: "Acme" }]);
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
    useWorkspaceStore.getState().selectProject("p-1");
    useSessionStore.getState().login("tok-alice");
    const { result } = renderHook(() => useLogout(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>
          <MemoryRouter>{children}</MemoryRouter>
        </QueryClientProvider>
      ),
    });

    act(() => result.current.mutate());

    await waitFor(() => expect(useSessionStore.getState().isLoggedIn).toBe(false));
    expect(client.getQueryCache().getAll()).toEqual([]);
    expect(useWorkspaceStore.getState()).toMatchObject({ selectedWorkspaceId: "", selectedWorkspaceSlug: "", selectedProjectId: "" });
    expect(localStorage.getItem("workspace")).toBeNull();
  });
});
