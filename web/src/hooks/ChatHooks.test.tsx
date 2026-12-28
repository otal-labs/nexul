import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { getChatUnreadKey, useFetchChatThreadIndicators, useFetchChatUnread, useFetchConversations, useMarkChatRead, usePostMessage } from "@/hooks/ChatHooks";
import { useChatDraftStore } from "@/stores/chatDraftStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  errorMessage: (e: unknown) => String(e),
}));
vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }));

const wrapper = ({ children }: { children: ReactNode }) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
};

beforeEach(() => {
  vi.mocked(api.get).mockReset();
  vi.mocked(api.post).mockReset();
});

describe("useFetchConversations", () => {
  it("loads conversations for the workspace, skipping without one", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: [{ id: "c1" }] });
    const { result } = renderHook(() => useFetchConversations("ws-1"), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual([{ id: "c1" }]));
    expect(api.get).toHaveBeenCalledWith("/api/chat/conversations", { params: { workspace_id: "ws-1", kind: "channel,voice_channel,dm,doc_thread" } });

    vi.mocked(api.get).mockClear();
    const { result: idle } = renderHook(() => useFetchConversations(undefined), { wrapper });
    expect(idle.current.fetchStatus).toBe("idle");
    expect(api.get).not.toHaveBeenCalled();
  });
});

describe("useFetchChatThreadIndicators", () => {
  // Naming every ticket put ~37 bytes per card in the URL, past nginx's header buffer on a big board.
  it("asks once per project, naming the project rather than every ticket on the board", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: { "t-1": true } });
    const { result } = renderHook(() => useFetchChatThreadIndicators("p-1"), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual({ "t-1": true }));
    expect(api.get).toHaveBeenCalledTimes(1);
    expect(api.get).toHaveBeenCalledWith("/api/chat/tickets/thread-status", { params: { project_id: "p-1" } });
  });
});

describe("useFetchChatUnread", () => {
  it("loads unread counts per conversation", async () => {
    vi.mocked(api.get).mockResolvedValue({ data: { c1: 3 } });
    const { result } = renderHook(() => useFetchChatUnread("ws-1"), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual({ c1: 3 }));
    expect(api.get).toHaveBeenCalledWith("/api/chat/unread", { params: { workspace_id: "ws-1" } });
  });
});

describe("usePostMessage", () => {
  it("shows the message as a pending row on send and swaps in the server copy on success", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapperWith = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    client.setQueryData(["getMe"], { user: { id: "u1" } });
    client.setQueryData(["getChatMessages", "c1"], []);
    const saved = { id: "m1", conversation_id: "c1", author_id: "u1", author_kind: "user", body: "hello", mentions: null };
    let resolvePost: (value: { data: typeof saved }) => void = () => {};
    vi.mocked(api.post).mockReturnValue(new Promise((resolve) => (resolvePost = resolve)));

    const { result } = renderHook(() => usePostMessage("c1"), { wrapper: wrapperWith });
    act(() => result.current.mutate({ body: "hello" }));
    await waitFor(() => expect(client.getQueryData(["getChatMessages", "c1"])).toHaveLength(1));
    const [pending] = client.getQueryData<{ id: string }[]>(["getChatMessages", "c1"])!;
    expect(pending).toMatchObject({ body: "hello", author_id: "u1", pending: true });

    act(() => resolvePost({ data: saved }));
    // The server copy keeps the pending row's key, so the row on screen is the same one and its entrance isn't cut short.
    await waitFor(() => expect(client.getQueryData(["getChatMessages", "c1"])).toEqual([{ ...saved, client_key: pending!.id }]));
  });

  it("sends queue only when the message should wait behind the Agent's turn", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapperWith = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    vi.mocked(api.post).mockResolvedValue({ data: { id: "m1", conversation_id: "c1" } });

    const { result } = renderHook(() => usePostMessage("c1"), { wrapper: wrapperWith });
    await act(() => result.current.mutateAsync({ body: "@Agent now" }));
    await act(() => result.current.mutateAsync({ body: "@Agent later", queue: true }));
    expect(vi.mocked(api.post).mock.calls.map((call) => call[1])).toEqual([{ body: "@Agent now" }, { body: "@Agent later", queue: true }]);
  });

  it("sends the computer picked for the Agent's turn only when there is one", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapperWith = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    vi.mocked(api.post).mockResolvedValue({ data: { id: "m1", conversation_id: "c1" } });

    const { result } = renderHook(() => usePostMessage("c1"), { wrapper: wrapperWith });
    await act(() => result.current.mutateAsync({ body: "@Agent here", computerId: "" }));
    await act(() => result.current.mutateAsync({ body: "@Agent there", computerId: "c-desk" }));
    expect(vi.mocked(api.post).mock.calls.map((call) => call[1])).toEqual([{ body: "@Agent here" }, { body: "@Agent there", computer_id: "c-desk" }]);
  });

  it("hands messages still waiting for a connection back to the draft when the page closes, in the order they were sent", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { id: "m1", conversation_id: "c1" } });
    const client = new QueryClient();
    const { result, unmount } = renderHook(() => usePostMessage("c1"), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    const draft = () => useChatDraftStore.getState().drafts["c1"];
    await act(() => result.current.mutateAsync({ body: "arrived" }));
    act(() => onlineManager.setOnline(false));
    await act(async () => ["first", "second"].forEach((body) => result.current.mutate({ body })));
    act(() => useChatDraftStore.getState().setDraft("c1", "typed since"));
    // The person may be reading another conversation by now.
    unmount();
    act(() => void window.dispatchEvent(new PageTransitionEvent("pagehide", { persisted: true })));
    expect(draft()).toBe("typed since");
    act(() => void window.dispatchEvent(new Event("pagehide")));
    expect(draft()).toBe("first\nsecond\ntyped since");

    act(() => useChatDraftStore.getState().setDraft("c1", ""));
    onlineManager.setOnline(true);
    // The app's client stays mounted and does this itself; the two messages would wait for the next test otherwise.
    await act(() => client.resumePausedMutations());
    expect(api.post).toHaveBeenCalledTimes(3);
    onlineManager.setOnline(false);
    act(() => void window.dispatchEvent(new Event("pagehide")));
    onlineManager.setOnline(true);
    expect(draft()).toBeUndefined();
  });

  it("drops the pending row when the post fails", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapperWith = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    client.setQueryData(["getChatMessages", "c1"], []);
    vi.mocked(api.post).mockRejectedValue(new Error("boom"));

    const { result } = renderHook(() => usePostMessage("c1"), { wrapper: wrapperWith });
    act(() => result.current.mutate({ body: "hello" }));
    await waitFor(() => expect(result.current.isError).toBe(true));
    expect(client.getQueryData(["getChatMessages", "c1"])).toEqual([]);
  });
});

describe("useMarkChatRead", () => {
  it("zeroes the conversation's count in every cached list holding it, without asking for the counts again", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData([getChatUnreadKey, "ws-1"], { c1: 3, c2: 2 });
    client.setQueryData([getChatUnreadKey, "ws-2"], { c1: 3 });
    vi.mocked(api.post).mockResolvedValue({ data: undefined });
    const { result } = renderHook(() => useMarkChatRead(), {
      wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await act(() => result.current.mutateAsync("c1"));
    expect([client.getQueryData([getChatUnreadKey, "ws-1"]), client.getQueryData([getChatUnreadKey, "ws-2"])]).toEqual([{ c1: 0, c2: 2 }, { c1: 0 }]);
    expect(client.getQueryState([getChatUnreadKey, "ws-1"])?.isInvalidated).toBe(false);
  });
});
