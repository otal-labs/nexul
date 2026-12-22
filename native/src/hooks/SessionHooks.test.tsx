import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react-native";
import type { ReactNode } from "react";

import { requestJSON } from "@/api/client";
import { useSignOut } from "@/hooks/SessionHooks";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

jest.mock("@/api/client", () => ({ api: {}, requestJSON: jest.fn() }));

jest.mock("expo-secure-store", () => {
  const secrets = new Map<string, string>();
  return {
    secrets,
    getItem: (key: string) => secrets.get(key) ?? null,
    setItem: jest.fn((key: string, value: string) => void secrets.set(key, value)),
    deleteItemAsync: async (key: string) => void secrets.delete(key),
  };
});

// sessionStore pulls in the real queryClient, which subscribes to this on mount; unmocked, its subscription lacks .remove() under jest.
jest.mock("expo-network", () => ({
  addNetworkStateListener: () => ({ remove: () => undefined }),
  getNetworkStateAsync: () => Promise.resolve({ isConnected: true }),
}));

const mockSecureStore = jest.requireMock("expo-secure-store") as { secrets: Map<string, string>; setItem: jest.Mock };

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  jest.mocked(requestJSON).mockReset();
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

  test("ends the session on the server it was signed in to", async () => {
    jest.mocked(requestJSON).mockResolvedValue(null);
    const { result } = await renderHook(() => useSignOut(), { wrapper });

    await act(async () => result.current.mutateAsync());

    expect(requestJSON).toHaveBeenCalledWith("https://nexul.example.com/api/auth/sessions/current", { method: "DELETE", token: "ses_abc" });
  });

  test("a keystore that refuses to write still leaves no token and still ends the session on the server", async () => {
    jest.mocked(requestJSON).mockResolvedValue(null);
    const { result } = await renderHook(() => useSignOut(), { wrapper });
    const refuse = () => {
      throw new Error("keystore");
    };
    mockSecureStore.setItem.mockImplementationOnce(refuse).mockImplementationOnce(refuse);

    await act(async () => result.current.mutateAsync());

    expect([...mockSecureStore.secrets.keys()]).toEqual([]);
    expect(requestJSON).toHaveBeenCalledTimes(1);
  });
});
