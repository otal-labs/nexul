import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Room } from "livekit-client";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { CallNotesNotice } from "@/components/voice/CallNotesNotice";
import type { CallNotesStanding } from "@/models/CallNotes";
import { useVoiceCallStore } from "@/stores/voiceCallStore";

const initialState = useVoiceCallStore.getState();

// A room whose reconnect gives its person another connection, as LiveKit's does.
const fakeRoom = () => {
  const listeners = new Set<() => void>();
  const room = {
    localParticipant: { sid: "PA_1" },
    on: (_: string, f: () => void) => listeners.add(f),
    off: (_: string, f: () => void) => listeners.delete(f),
  };
  const reconnect = () => {
    room.localParticipant.sid = "PA_2";
    listeners.forEach((f) => f());
  };
  return { room: room as unknown as Room, reconnect };
};

const seen = vi.fn();
let agent = false;
let standing: Record<string, CallNotesStanding> = {};
const state = (connection: string) => ({
  available: true,
  running: { transcript_id: "t-1", started_by: "u-1", started_by_name: "Alice", started_at: "2026-01-01T00:00:00Z", sent_to: "speech.example.com", readers: "conversation", summary_agent: agent, standing: standing[connection] ?? "unseen" },
});

beforeEach(() => {
  useVoiceCallStore.setState(initialState, true);
  standing = {};
  agent = false;
  seen.mockClear();
  vi.spyOn(api, "get").mockImplementation((_url, config) => Promise.resolve({ data: state((config?.params as { connection: string }).connection) }));
  vi.spyOn(api, "post").mockImplementation((url, body) => {
    if (url.endsWith("/opt-out")) {
      standing.PA_1 = "left_out";
      return Promise.resolve({ data: state("PA_1") });
    }
    const { connection } = body as { connection: string };
    seen(body);
    standing[connection] = "waiting";
    return Promise.resolve({ data: state(connection) });
  });
});

// jsdom lays nothing out: the notice gets a box, and what is on top of it is what a test says, else the notice itself.
let onTop: Element | null = null;
beforeEach(() => {
  onTop = null;
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 800, 60));
  document.elementFromPoint = () => onTop ?? screen.queryByRole("status")?.firstElementChild ?? null;
});

const show = (room: Room) => {
  useVoiceCallStore.setState({ activeConversationId: "c-1", activeChannelName: "standup", status: "connected", room });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <CallNotesNotice />
    </QueryClientProvider>,
  );
};

describe("CallNotesNotice", () => {
  it("says it was seen on this connection, and again on the one a reconnect makes", async () => {
    const { room, reconnect } = fakeRoom();
    show(room);
    expect(await screen.findByText("Call notes are on in standup.")).toBeVisible();
    expect(screen.getByText("speech.example.com")).toBeVisible();
    await waitFor(() => expect(seen).toHaveBeenCalledWith({ transcript_id: "t-1", connection: "PA_1", summary_agent: true }));
    act(reconnect);
    await waitFor(() => expect(seen).toHaveBeenLastCalledWith({ transcript_id: "t-1", connection: "PA_2", summary_agent: true }));
  });

  it("has the status box there before the notice, for screen readers", () => {
    show(fakeRoom().room);
    expect(screen.getByRole("status")).toBeEmptyDOMElement();
  });

  it("says nothing while the notice is pinched out of the screen", async () => {
    const view = { offsetLeft: 0, offsetTop: 300, width: 400, height: 300 };
    vi.stubGlobal("visualViewport", view);
    show(fakeRoom().room);
    await screen.findByText("Call notes are on in standup.");
    expect(seen).not.toHaveBeenCalled();
    Object.assign(view, { offsetTop: 0, width: 800, height: 600 });
    act(() => void document.dispatchEvent(new Event("visibilitychange")));
    await waitFor(() => expect(seen).toHaveBeenCalledTimes(1));
    vi.unstubAllGlobals();
  });

  it("says nothing while the page is out of view", async () => {
    const hidden = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    show(fakeRoom().room);
    await screen.findByText("Call notes are on in standup.");
    expect(seen).not.toHaveBeenCalled();
    hidden.mockReturnValue("visible");
    act(() => void document.dispatchEvent(new Event("visibilitychange")));
    await waitFor(() => expect(seen).toHaveBeenCalledTimes(1));
    hidden.mockRestore();
  });

  it("says nothing while something lies over it", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    onTop = document.body;
    show(fakeRoom().room);
    await screen.findByText("Call notes are on in standup.");
    await vi.advanceTimersByTimeAsync(7000);
    expect(seen).not.toHaveBeenCalled();
    onTop = null;
    await vi.advanceTimersByTimeAsync(3000);
    await waitFor(() => expect(seen).toHaveBeenCalledTimes(1));
    vi.useRealTimers();
  });

  it("moves into what is in full screen, and back", async () => {
    const tile = document.body.appendChild(document.createElement("div"));
    let shown: Element | null = tile;
    Object.defineProperty(document, "fullscreenElement", { get: () => shown, configurable: true });
    show(fakeRoom().room);
    expect(tile).toContainElement(await screen.findByText("Call notes are on in standup."));
    shown = null;
    act(() => void document.dispatchEvent(new Event("fullscreenchange")));
    expect(tile).toBeEmptyDOMElement();
    expect(screen.getByText("Call notes are on in standup.")).toBeVisible();
    // @ts-expect-error jsdom has no full screen of its own to put back.
    delete document.fullscreenElement;
    tile.remove();
  });

  it("says whose agent gets the transcript, and that it stays there", async () => {
    agent = true;
    show(fakeRoom().room);
    expect(await screen.findByText(/goes to Alice's agent for a summary\. It stays in Alice's agent history, also after 90 days or a delete\./)).toBeVisible();
  });

  it("leaves someone out on one click and keeps the notice", async () => {
    show(fakeRoom().room);
    await userEvent.click(await screen.findByRole("button", { name: "Leave me out" }));
    expect(await screen.findByText("You are left out for the rest of this call.")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Leave me out" })).toBeNull();
  });
});
