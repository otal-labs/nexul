import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { requestJSON } from "@/api/client";
import { useSignOut } from "@/hooks/SessionHooks";
import { clearPushToken } from "@/push/pushToken";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

jest.mock("@/api/client", () => ({ api: {}, requestJSON: jest.fn() }));

jest.mock("@/push/pushToken", () => ({
  registerPushToken: jest.fn(async () => undefined),
  clearPushToken: jest.fn(async () => undefined),
}));

jest.mock("expo-secure-store", () => {
  const secrets = new Map<string, string>();
  return {
    getItem: (key: string) => secrets.get(key) ?? null,
    setItem: (key: string, value: string) => void secrets.set(key, value),
  };
});

// sessionStore pulls in the real queryClient, which subscribes to this on mount; unmocked, its subscription lacks .remove() under jest.
jest.mock("expo-network", () => ({
  addNetworkStateListener: () => ({ remove: () => undefined }),
  getNetworkStateAsync: () => Promise.resolve({ isConnected: true }),
}));

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  jest.mocked(requestJSON).mockReset();
  jest.mocked(clearPushToken).mockClear();
  useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
});

afterEach(() => onlineManager.setOnline(true));

describe("useSignOut", () => {
  test.each([
    ["there is no connection", false, () => Promise.reject(new TypeError("Network request failed"))],
    ["the server refuses", true, () => Promise.reject(new Error("500"))],
    ["the server never answers", true, () => new Promise<never>(() => undefined)],
  ])("signs the phone out when %s", async (_, online, answer) => {
    onlineManager.setOnline(online);
    jest.mocked(requestJSON).mockImplementation(answer);
    const { result } = await renderHook(() => useSignOut(), { wrapper });

    await act(async () => result.current.mutate());

    expect(useSessionStore.getState()).toMatchObject({ host: null, signedIn: false });
    expect(readSessionToken()).toBeNull();
  });

  test("ends the session on the server it was signed in to, its push token first", async () => {
    jest.mocked(requestJSON).mockResolvedValue(null);
    const { result } = await renderHook(() => useSignOut(), { wrapper });

    await act(async () => result.current.mutateAsync());

    expect(clearPushToken).toHaveBeenCalledWith("https://nexul.example.com", "ses_abc");
    expect(requestJSON).toHaveBeenCalledWith("https://nexul.example.com/api/auth/sessions/current", { method: "DELETE", token: "ses_abc" });
    const clearOrder = jest.mocked(clearPushToken).mock.invocationCallOrder[0] ?? Infinity;
    const deleteOrder = jest.mocked(requestJSON).mock.invocationCallOrder[0] ?? Infinity;
    expect(clearOrder).toBeLessThan(deleteOrder);
  });
});
