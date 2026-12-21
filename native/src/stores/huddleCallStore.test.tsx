import { waitFor } from "@testing-library/react-native";
import { AppState, type AppStateStatus } from "react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useHuddleCallStore } from "@/stores/huddleCallStore";

jest.mock("@/api/client", () => ({ api: { post: jest.fn() } }));

const mockNative = { missing: false, startAudioSession: jest.fn(async () => undefined), stopAudioSession: jest.fn(async () => undefined) };
jest.mock("@/lib/liveKit", () => ({
  loadLiveKit: async () => {
    if (mockNative.missing) throw new Error("WebRTC native module not found");
    return {
      AudioSession: { startAudioSession: () => mockNative.startAudioSession(), stopAudioSession: () => mockNative.stopAudioSession() },
      livekit: jest.requireMock("livekit-client"),
    };
  },
}));

type MockHandler = (reason?: number) => void;

interface FakeRoom {
  handlers: Map<string, MockHandler>;
  connect: jest.Mock;
  disconnect: jest.Mock;
}

jest.mock("livekit-client", () => {
  const rooms: unknown[] = [];
  class Room {
    handlers = new Map<string, MockHandler>();
    remoteParticipants = new Map([["someone", {}]]);
    localParticipant = {
      isMicrophoneEnabled: false,
      setMicrophoneEnabled: async (on: boolean) => {
        this.localParticipant.isMicrophoneEnabled = on;
      },
    };
    connect = jest.fn(async () => undefined);
    disconnect = jest.fn(async () => undefined);
    constructor() {
      rooms.push(this);
    }
    on(event: string, handler: MockHandler) {
      this.handlers.set(event, handler);
      return this;
    }
  }
  return {
    rooms,
    Room,
    RoomEvent: { ParticipantConnected: "connected", ParticipantDisconnected: "disconnected", Disconnected: "roomDisconnected" },
    DisconnectReason: { CLIENT_INITIATED: 1, PARTICIPANT_REMOVED: 4 },
  };
});

const rooms = (jest.requireMock("livekit-client") as { rooms: FakeRoom[] }).rooms;
const post = jest.mocked(api.post);
const token = { ws_url: "wss://lk.example.com", token: "t" };

describe("huddleCallStore", () => {
  beforeEach(() => {
    useHuddleCallStore.getState().leave();
    useHuddleCallStore.setState({ failure: null });
    post.mockReset();
    post.mockResolvedValue(token);
    rooms.length = 0;
    mockNative.missing = false;
    mockNative.startAudioSession.mockReset();
    mockNative.stopAudioSession.mockReset();
  });

  test("a build without LiveKit's native module says to update and asks for no token", async () => {
    mockNative.missing = true;
    await useHuddleCallStore.getState().join("c1");

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", failure: { conversationId: "c1", message: "Update Nexul to join huddles from your phone" } });
    expect(post).not.toHaveBeenCalledWith("/api/voice/c1/token");
  });

  test("a refused join shows the server's reason and starts no audio", async () => {
    post.mockRejectedValueOnce(new ApiError(403, { message: "a huddle is joined by whoever can post in its thread", code: "FORBIDDEN" }, "forbidden"));
    await useHuddleCallStore.getState().join("c1");

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", failure: { conversationId: "c1", message: "a huddle is joined by whoever can post in its thread" } });
    expect(mockNative.startAudioSession).not.toHaveBeenCalled();
    expect(rooms).toHaveLength(0);
  });

  test("joining another thread's huddle hangs up the first, one call at a time", async () => {
    await useHuddleCallStore.getState().join("c1");
    expect(useHuddleCallStore.getState()).toMatchObject({ conversationId: "c1", status: "connected", micOn: true });

    await useHuddleCallStore.getState().join("c2");

    expect(rooms[0]?.disconnect).toHaveBeenCalled();
    expect(post).toHaveBeenCalledWith("/api/voice/c1/leave");
    expect(useHuddleCallStore.getState()).toMatchObject({ conversationId: "c2", status: "connected" });
  });

  test("the server taking you out ends the call and says why", async () => {
    await useHuddleCallStore.getState().join("c1");
    rooms[0]?.handlers.get("roomDisconnected")?.(4);

    expect(useHuddleCallStore.getState()).toMatchObject({
      status: "idle",
      failure: { conversationId: "c1", message: "You were taken out of the huddle: you can no longer open this conversation" },
    });
    expect(post).toHaveBeenCalledWith("/api/voice/c1/leave");
  });

  test("sending the app to the background leaves the huddle as Leave does", async () => {
    const handlers: ((state: AppStateStatus) => void)[] = [];
    jest.spyOn(AppState, "addEventListener").mockImplementation((_, handler) => {
      handlers.push(handler);
      return { remove: () => undefined };
    });
    await useHuddleCallStore.getState().join("c1");

    handlers.forEach((handler) => handler("inactive"));
    expect(useHuddleCallStore.getState().status).toBe("connected");
    handlers.forEach((handler) => handler("background"));

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", conversationId: null, failure: null });
    expect(rooms[0]?.disconnect).toHaveBeenCalled();
    expect(post).toHaveBeenCalledWith("/api/voice/c1/leave");
  });

  // The first start waits for its release; later ones finish at once. Each start and stop lands in `audio` in the order it finishes.
  const holdFirstAudioStart = () => {
    const audio: string[] = [];
    let release!: () => void;
    const held = new Promise<void>((resolve) => (release = resolve));
    mockNative.startAudioSession.mockImplementationOnce(async () => {
      await held;
      audio.push("start");
      return undefined;
    });
    mockNative.startAudioSession.mockImplementation(async () => {
      audio.push("start");
      return undefined;
    });
    mockNative.stopAudioSession.mockImplementation(async () => {
      audio.push("stop");
      return undefined;
    });
    return { audio, release };
  };

  test("Leave pressed while the audio session starts leaves no audio session running and connects no room", async () => {
    const { audio, release } = holdFirstAudioStart();
    const joining = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(mockNative.startAudioSession).toHaveBeenCalled());

    useHuddleCallStore.getState().leave();
    release();
    await joining;

    expect(useHuddleCallStore.getState().status).toBe("idle");
    expect(audio.at(-1)).toBe("stop");
    expect(rooms[0]?.connect).not.toHaveBeenCalled();
  });

  test("joining another thread while the first one's audio session starts keeps the new call's audio", async () => {
    const { audio, release } = holdFirstAudioStart();
    const first = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(mockNative.startAudioSession).toHaveBeenCalled());

    await useHuddleCallStore.getState().join("c2");
    release();
    await first;

    expect(useHuddleCallStore.getState()).toMatchObject({ conversationId: "c2", status: "connected" });
    expect(audio.at(-1)).toBe("start");
  });
});
