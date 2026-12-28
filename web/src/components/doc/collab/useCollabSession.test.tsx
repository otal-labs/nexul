import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode, type ReactNode } from "react";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import { toast } from "sonner";
import { describe, expect, it, vi } from "vitest";

import { Awareness, encodeAwarenessUpdate } from "y-protocols/awareness";
import { Doc, encodeStateAsUpdate } from "yjs";

import { avatarFillHex } from "@nexul/client-core/avatarFill";
import type { LiveSocket } from "@nexul/client-core/liveSocket";

import { api } from "@/api/client";
import { toBase64 } from "@/lib/collab/binary";
import { useCollabSession } from "@/components/doc/collab/useCollabSession";
import { DocPresenceBar } from "@/components/doc/DocPresenceBar";
import { useFetchDoc } from "@/hooks/DocHooks";
import { useViewAsStore } from "@/stores/viewAsStore";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(() => Promise.resolve({ data: { ticket: "wst_1" } })), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  resolveWSBase: vi.fn(() => "ws://test"),
  errorMessage: vi.fn(),
}));

const withClient = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
    {children}
  </QueryClientProvider>
);

class FakeSocket implements LiveSocket {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  send = vi.fn();
  close = vi.fn();

  dispatch(raw: string) {
    this.onmessage?.({ data: raw });
  }
}

const framesOf = (socket: FakeSocket, type: string) =>
  socket.send.mock.calls
    .map((c) => JSON.parse(c[0] as string) as { type: string })
    .filter((f) => f.type === type);

const makeSocket = () => {
  const socket = new FakeSocket();
  return { socket, factory: () => socket };
};

// connect() is deferred by a tick (ws-25, see useCollabSession.ts), so tests must let that tick pass before a wsFactory-produced socket has its handlers wired up.
const flushConnect = () => act(() => new Promise((r) => setTimeout(r, 0)));

const remotePresence = () => {
  const remote = new Awareness(new Doc());
  remote.clientID = 7;
  remote.setLocalState({ user: { name: "Bob", color: "#22c55e", activity: "viewing" } });
  remote.setLocalState({ user: { name: "Bob", color: "#22c55e", activity: "viewing" } });
  return btoa(String.fromCharCode(...encodeAwarenessUpdate(remote, [7])));
};

const presenceOf = (clientID: number, user: Record<string, string>) => {
  const remote = new Awareness(new Doc());
  remote.clientID = clientID;
  remote.setLocalState({ user });
  remote.setLocalState({ user });
  return btoa(String.fromCharCode(...encodeAwarenessUpdate(remote, [clientID])));
};

describe("useCollabSession", () => {
  it("opens no room while viewing as another member, since the socket would edit as the signed-in one", async () => {
    useViewAsStore.getState().start({ workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice", name: "Alice", avatarUrl: "" });
    const factory = vi.fn();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: withClient,
    });
    await flushConnect();
    useViewAsStore.getState().exit();
    expect(result.current).toBeNull();
    expect(factory).not.toHaveBeenCalled();
  });

  it("stays null and never opens a socket without a token (buildCollabURL requires one)", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", null, { wsFactory: factory }), {
      wrapper: withClient,
    });
    expect(result.current).toBeNull();
    await flushConnect();
    expect(socket.send).not.toHaveBeenCalled();
  });

  it("creates the session with a colored presence for the acting user", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: withClient,
    });
    expect(result.current).not.toBeNull();
    const session = result.current!;
    expect(session.user.name).toBe("Alice");
    expect(session.user.activity).toBe("editing");
    expect(session.user.color).toMatch(/^#/);

    await flushConnect();
    act(() => socket.onopen?.({}));
    await waitFor(() => expect(framesOf(socket, "hello")).toHaveLength(1));
  });

  it("shows a person with no display name to peers by their login, never as You", () => {
    const { factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "", "token-1", { wsFactory: factory, login: "lena" }), {
      wrapper: withClient,
    });
    expect(result.current!.user.name).toBe("lena");
    expect(result.current!.provider.awareness.getLocalState()?.user).toMatchObject({ name: "lena" });
  });

  it("colours a known person's cursor with their avatar fill as hex, the only form the cursor plugin draws a selection from", () => {
    const { factory } = makeSocket();
    const opts = { wsFactory: factory, login: "alice" };
    const first = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", opts), { wrapper: withClient });
    const second = renderHook(() => useCollabSession("doc-2", "edit", "Alice", "token-1", opts), { wrapper: withClient });

    expect(first.result.current!.user.color).toMatch(/^#[0-9a-f]{6}$/);
    expect(first.result.current!.user.color).toBe(avatarFillHex("alice"));
    expect(second.result.current!.user.color).toBe(avatarFillHex("alice"));
  });

  it("derives participants from relayed awareness (viewers included)", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "view", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: withClient,
    });
    await flushConnect();
    act(() => socket.onopen?.({}));
    socket.dispatch(JSON.stringify({ type: "presence", from: "bob", client_id: 7, payload: remotePresence() }));

    await waitFor(() => {
      expect(result.current?.participants.some((p) => p.name === "Bob" && p.activity === "viewing")).toBe(true);
    });
  });

  it("lists each person once however many tabs they have open, the viewer's own other tabs included", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(
      () => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory, userId: "u-alice" }),
      { wrapper: withClient },
    );
    await flushConnect();
    act(() => socket.onopen?.({}));
    const bob = { name: "Bob", id: "u-bob", color: "#22c55e", activity: "editing" };
    const cara = { name: "Cara", id: "u-cara", color: "#0ea5e9", activity: "viewing" };
    const alice = { name: "Alice", id: "u-alice", color: "#6366f1", activity: "editing" };
    for (const [clientID, user] of [[7, bob], [8, bob], [9, bob], [10, cara], [11, alice]] as const) {
      socket.dispatch(JSON.stringify({ type: "presence", from: user.id, client_id: clientID, payload: presenceOf(clientID, user) }));
    }

    await waitFor(() => expect(result.current?.participants.map((p) => p.name)).toContain("Cara"));
    expect(result.current?.participants.map((p) => p.name)).toEqual(["Alice", "Bob", "Cara"]);
  });

  it("flags unresolvable payloads and resets to a fresh session", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: withClient,
    });
    const first = result.current!;
    await flushConnect();
    act(() => socket.onopen?.({}));

    act(() => socket.dispatch(JSON.stringify({ type: "update", from: "bob", seq: 1, payload: btoa("		") })));
    await waitFor(() => expect(result.current?.applyError).toBe(true));

    act(() => result.current?.dismissApplyError());
    expect(result.current?.applyError).toBe(false);

    act(() => result.current?.resetSession());
    await waitFor(() => expect(result.current).not.toBeNull());
    expect(result.current?.doc).not.toBe(first.doc);
  });

  it("feeds the registered state getter into commits", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: withClient,
    });
    act(() => result.current?.setGetState(() => ({ title: "Spec", body: '{"type":"doc"}' })));
    await flushConnect();
    act(() => socket.onopen?.({}));

    // Make a local edit so the session is dirty, then flush.
    act(() => result.current?.doc.getText("body").insert(0, "draft"));
    act(() => result.current?.provider.flushCommit());

    await waitFor(() => {
      const commits = framesOf(socket, "commit") as unknown as { title: string; body: string }[];
      expect(commits.length).toBeGreaterThan(0);
      expect(commits[0]?.title).toBe("Spec");
      expect(commits[0]?.body).toBe('{"type":"doc"}');
    });
  });

  // Closing the tab runs no cleanup, so what was typed since the last commit stayed out of the stored body.
  it("commits what was typed as the page goes out of sight, before the commit loop is due", async () => {
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), { wrapper: withClient });
    act(() => result.current?.setGetState(() => ({ title: "", body: '{"type":"doc"}' })));
    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => result.current?.doc.getText("body").insert(0, "last words"));
    expect(framesOf(socket, "commit")).toHaveLength(0);

    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    document.dispatchEvent(new Event("visibilitychange"));
    visibility.mockRestore();

    expect(framesOf(socket, "commit")).toMatchObject([{ body: '{"type":"doc"}' }]);
  });

  // A reset means a server-side write replaced the body; rejoining before it reloads would seed the old body again.
  it("on a reset, reloads the doc and passes its title on before starting a fresh session", async () => {
    const { socket, factory } = makeSocket();
    vi.mocked(api.get).mockResolvedValueOnce({ data: { id: "doc-1", title: "Plan", body: "{}" } });
    const { result } = renderHook(
      () => {
        useFetchDoc("doc-1");
        return useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory });
      },
      { wrapper: withClient },
    );
    await waitFor(() => expect(api.get).toHaveBeenCalledTimes(1));
    const first = result.current!;
    const onRemoteTitle = vi.fn();
    act(() => first.setOnRemoteTitle(onRemoteTitle));
    await flushConnect();
    act(() => socket.onopen?.({}));

    let reload: (doc: unknown) => void = () => {};
    vi.mocked(api.get).mockReturnValueOnce(new Promise((resolve) => (reload = resolve)));
    act(() => socket.dispatch(JSON.stringify({ type: "reset" })));
    await waitFor(() => expect(api.get).toHaveBeenCalledTimes(2));
    expect(result.current?.doc).toBe(first.doc);

    await act(async () => reload({ data: { id: "doc-1", title: "Agent title", body: "{}" } }));
    await waitFor(() => expect(result.current?.doc).not.toBe(first.doc));
    expect(onRemoteTitle).toHaveBeenCalledWith("Agent title");
  });

  it("on a reset over text not saved yet, says so and offers that text, and says nothing to someone who only read", async () => {
    const warning = vi.spyOn(toast, "warning");
    const copied = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: copied } });
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), { wrapper: withClient });
    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => result.current!.setGetState(() => ({ title: "", body: "Half a sentence" })));
    const first = result.current!.doc;
    act(() => socket.dispatch(JSON.stringify({ type: "reset" })));
    await waitFor(() => expect(result.current?.doc).not.toBe(first));
    expect(warning).not.toHaveBeenCalled();

    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => void result.current!.doc.getText("body").insert(0, "Half a sentence"));
    act(() => socket.dispatch(JSON.stringify({ type: "reset" })));
    await waitFor(() => expect(warning).toHaveBeenCalledWith("This text was replaced while you were typing", expect.anything()));
    const { action } = warning.mock.lastCall![1] as unknown as { action: { onClick: (event: Event) => void } };
    const press = () => {
      const event = new MouseEvent("click", { cancelable: true });
      action.onClick(event);
      return event;
    };
    const dismiss = vi.spyOn(toast, "dismiss");
    copied.mockRejectedValueOnce(new Error("denied"));
    expect(press().defaultPrevented, "the toast closes itself on a press unless told not to").toBe(true);
    await waitFor(() => expect(copied).toHaveBeenCalledWith("Half a sentence"));
    await act(async () => {});
    expect(dismiss, "it holds the only copy").not.toHaveBeenCalled();
    press();
    await waitFor(() => expect(dismiss).toHaveBeenCalled());
    vi.unstubAllGlobals();
  });

  it("offers the text on screen to someone who typed none of it, when a peer's words in it were refused", async () => {
    const warning = vi.spyOn(toast, "warning").mockClear();
    const { socket, factory } = makeSocket();
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), { wrapper: withClient });
    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => result.current!.setGetState(() => ({ title: "", body: "Past the limit" })));
    act(() => socket.dispatch(JSON.stringify({ type: "commit", from: "u-2", client_id: 9, base_seq: 3, refused: true })));
    act(() => socket.dispatch(JSON.stringify({ type: "reset" })));
    await waitFor(() => expect(warning).toHaveBeenCalledWith("This text was replaced", expect.anything()));
  });

  it("offers the words kept for a fresh session that is reset before the text they belong to is in", async () => {
    const sockets: FakeSocket[] = [];
    const factory = () => {
      const socket = new FakeSocket();
      sockets.push(socket);
      return socket;
    };
    const warn = vi.spyOn(toast, "warning");
    vi.mocked(api.get).mockResolvedValue({ data: { id: "doc-1", body: "saved", title: "T" } });
    const { result } = renderHook(
      () => {
        useFetchDoc("doc-1");
        return useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory });
      },
      { wrapper: withClient },
    );
    const nth = async (n: number) => {
      await waitFor(() => expect(sockets.length).toBe(n), { timeout: 3000 });
      act(() => sockets[n - 1]!.onopen?.({}));
    };
    const say = (frame: unknown) => act(() => sockets.at(-1)!.dispatch(JSON.stringify(frame)));
    const init = { type: "init", seq: 0, updates: [], presence: [], saved: "n1" };

    await nth(1);
    act(() => result.current?.setGetState(() => ({ title: "", body: "saved and my words" })));
    say({ ...init, seeds: true });
    say({ type: "seed", body: "saved" });
    act(() => result.current!.provider.seed(() => result.current!.doc.getText("p").insert(0, "saved")));
    act(() => result.current!.doc.getText("p").insert(5, " and my words"));
    act(() => sockets[0]!.onclose?.({}));
    const other = new Doc();
    other.getText("p").insert(0, "saved");
    await nth(2);
    say({ ...init, seq: 1, updates: [{ seq: 1, kind: "update", actor_id: "b", payload: toBase64(encodeStateAsUpdate(other)) }] });
    await nth(3);
    expect(result.current?.kept).toBe("saved and my words");
    say({ ...init, seq: 2, awaits: true });
    expect(warn).not.toHaveBeenCalled();
    say({ type: "reset", seq: 3 });
    await nth(4);
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it.each([
    ["view", "live", "live"],
    ["edit", "loading text", "live"],
  ] as const)("in %s mode, while nobody has loaded the text, the header says %s, then %s", async (mode, waiting, after) => {
    const { socket, factory } = makeSocket();
    const Header = () => <DocPresenceBar session={useCollabSession("doc-1", mode, "Alice", "token-1", { wsFactory: factory })} updatedAt="2026-12-28T05:00:00Z" />;
    render(<Header />, { wrapper: withClient });
    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => socket.dispatch(JSON.stringify({ type: "init", seq: 0, updates: [], presence: [], saved: "n1", awaits: true })));
    expect(screen.getByText(waiting)).toBeInTheDocument();

    const other = new Doc();
    other.getText("p").insert(0, "saved");
    act(() => socket.dispatch(JSON.stringify({ type: "update", seq: 1, from: "b", payload: toBase64(encodeStateAsUpdate(other)) })));
    expect(screen.getByText(after)).toBeInTheDocument();
  });

  it("loads no text the editor can't hold into the room, and reads the doc again to show it", async () => {
    const { socket, factory } = makeSocket();
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const { result } = renderHook(() => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }), {
      wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
    });
    await flushConnect();
    act(() => socket.onopen?.({}));
    act(() => socket.dispatch(JSON.stringify({ type: "init", seq: 0, updates: [], presence: [], saved: "n1", seeds: true })));
    act(() => socket.dispatch(JSON.stringify({ type: "seed", body: JSON.stringify({ type: "doc", content: [{ type: "embed", attrs: { src: "x" } }] }) })));

    expect(result.current?.seed).toBe("");
    expect(socket.close).toHaveBeenCalled();
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["getDoc", "doc-1"] });
    expect(framesOf(socket, "update")).toHaveLength(0);
  });

  // A note's room reloads the note's own query on a reset; reloading the doc key would rejoin with the stale file.
  it("joins a note's room by its path and, on a reset, reloads the query the caller names", async () => {
    const urls: string[] = [];
    const { socket } = makeSocket();
    const factory = (url: string) => {
      urls.push(url);
      return socket;
    };
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const { result } = renderHook(
      () =>
        useCollabSession("notes/m-1", "edit", "Alice", "token-1", { wsFactory: factory, reloadKey: ["noteFile", "m-1"] }),
      { wrapper: ({ children }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> },
    );
    const first = result.current!;
    await flushConnect();
    expect(urls[0]).toBe("ws://test/ws/collab/notes/m-1?mode=edit&ticket=wst_1");
    act(() => socket.onopen?.({}));

    act(() => socket.dispatch(JSON.stringify({ type: "reset" })));
    await waitFor(() => expect(result.current?.doc).not.toBe(first.doc));
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["noteFile", "m-1"] });
  });

  // Guards two regressions: StrictMode's double-invoke permanently killing the session, and the
  // throwaway instance that fix left opening a real socket of its own.
  it("reconnects cleanly through a StrictMode double-invoke instead of dying on the synthetic cleanup", async () => {
    const sockets: FakeSocket[] = [];
    const factory = () => {
      const socket = new FakeSocket();
      sockets.push(socket);
      return socket;
    };

    const { result } = renderHook(
      () => useCollabSession("doc-1", "edit", "Alice", "token-1", { wsFactory: factory }),
      { wrapper: ({ children }) => <StrictMode>{withClient({ children })}</StrictMode> },
    );
    expect(result.current).not.toBeNull();

    await flushConnect();

    // The throwaway StrictMode instance never opens a real socket; only the surviving instance's deferred connect() runs.
    expect(sockets).toHaveLength(1);

    act(() => sockets[0]?.onopen?.({}));
    expect(result.current?.connected).toBe(true);
  });
});
