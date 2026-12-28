import { waitFor } from "@testing-library/react-native";
import { AppState, PermissionsAndroid, Platform, type AppStateStatus, type PermissionStatus } from "react-native";

import { api } from "@/api/client";
import { ApiError } from "@/api/errors";
import { useHuddleCallStore } from "@/stores/huddleCallStore";

jest.mock("@/api/client", () => ({ api: { post: jest.fn() } }));

const mockNative = {
  missing: false,
  alone: false,
  startAudioSession: jest.fn(async () => undefined),
  stopAudioSession: jest.fn(async () => undefined),
  connect: jest.fn(async () => undefined),
  micAnswered: jest.fn(async () => undefined),
};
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
  remoteParticipants: Map<string, object>;
  connect: jest.Mock;
  disconnect: jest.Mock;
}

jest.mock("livekit-client", () => {
  const rooms: unknown[] = [];
  class Room {
    handlers = new Map<string, MockHandler>();
    remoteParticipants = new Map<string, object>(mockNative.alone ? [] : [["someone", {}]]);
    localParticipant = {
      isMicrophoneEnabled: false,
      setMicrophoneEnabled: async (on: boolean) => {
        await mockNative.micAnswered();
        this.localParticipant.isMicrophoneEnabled = on;
      },
    };
    connect = jest.fn(() => mockNative.connect());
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
    DisconnectReason: { CLIENT_INITIATED: 1, DUPLICATE_IDENTITY: 2, PARTICIPANT_REMOVED: 4 },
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
    mockNative.alone = false;
    mockNative.startAudioSession.mockReset();
    mockNative.stopAudioSession.mockReset();
    mockNative.connect.mockReset();
    mockNative.micAnswered.mockReset();
  });

  afterEach(() => {
    jest.useRealTimers();
    jest.restoreAllMocks();
    Object.assign(AppState, { currentState: "active" });
  });

  const held = <T = undefined,>() => {
    let release!: (value: T) => void;
    const promise = new Promise<T>((resolve) => (release = resolve));
    return { promise, release };
  };

  const appStateHandlers = () => {
    const handlers: ((state: AppStateStatus) => void)[] = [];
    jest.spyOn(AppState, "addEventListener").mockImplementation((_, handler) => {
      handlers.push(handler);
      return { remove: () => undefined };
    });
    return (state: AppStateStatus) => handlers.forEach((handler) => handler(state));
  };

  const onAndroid = () => jest.replaceProperty(Platform, "OS", "android");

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

  test("joining the same huddle on another device ends the call here and never says you left it", async () => {
    await useHuddleCallStore.getState().join("c-1");

    rooms[0]?.handlers.get("roomDisconnected")?.(2);

    expect(useHuddleCallStore.getState().status).toBe("idle");
    expect(useHuddleCallStore.getState().failure).toEqual({ conversationId: "c-1", message: "You joined this huddle on another device" });
    expect(mockNative.stopAudioSession).toHaveBeenCalled();
    expect(post).not.toHaveBeenCalledWith("/api/voice/c-1/leave");
  });

  test("sending the app to the background leaves the huddle as Leave does", async () => {
    const appState = appStateHandlers();
    await useHuddleCallStore.getState().join("c1");

    appState("inactive");
    expect(useHuddleCallStore.getState().status).toBe("connected");
    appState("background");

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", conversationId: null, failure: null });
    expect(rooms[0]?.disconnect).toHaveBeenCalled();
    expect(mockNative.stopAudioSession).toHaveBeenCalled();
    expect(post).toHaveBeenCalledWith("/api/voice/c1/leave");
  });

  // The first start waits for its release; later ones finish at once. Each start and stop lands in `audio` in the order it finishes.
  const holdFirstAudioStart = () => {
    const audio: string[] = [];
    const first = held();
    mockNative.startAudioSession.mockImplementationOnce(async () => {
      await first.promise;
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
    return { audio, release: () => first.release(undefined) };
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

  test("pressing Join again on the thread already connecting starts no second join", async () => {
    const joining = useHuddleCallStore.getState().join("c1");
    await useHuddleCallStore.getState().join("c1");
    await joining;

    expect(post.mock.calls.filter(([url]) => url === "/api/voice/c1/token")).toHaveLength(1);
    expect(post).not.toHaveBeenCalledWith("/api/voice/c1/leave");
    expect(useHuddleCallStore.getState().status).toBe("connected");
  });

  test("Leave pressed while the join token is on its way starts no audio and opens no room", async () => {
    const tokenSent = held<typeof token>();
    post.mockReturnValueOnce(tokenSent.promise);
    const joining = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(post).toHaveBeenCalledWith("/api/voice/c1/token"));

    useHuddleCallStore.getState().leave();
    tokenSent.release(token);
    await joining;

    expect(useHuddleCallStore.getState().status).toBe("idle");
    expect(mockNative.startAudioSession).not.toHaveBeenCalled();
    expect(rooms).toHaveLength(0);
  });

  test("Leave pressed while the room connects disconnects that room", async () => {
    const connected = held();
    mockNative.connect.mockReturnValueOnce(connected.promise);
    const joining = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(rooms[0]?.connect).toHaveBeenCalled());

    useHuddleCallStore.getState().leave();
    connected.release(undefined);
    await joining;

    expect(useHuddleCallStore.getState().status).toBe("idle");
    expect(rooms[0]?.disconnect).toHaveBeenCalled();
  });

  test("Leave pressed while the microphone is being switched on hangs up and stays out", async () => {
    const answered = held();
    mockNative.micAnswered.mockReturnValueOnce(answered.promise);
    const joining = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(mockNative.micAnswered).toHaveBeenCalled());

    useHuddleCallStore.getState().leave();
    expect(rooms[0]?.disconnect).toHaveBeenCalled();
    answered.release(undefined);
    await joining;

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", room: null, conversationId: null, micOn: false });
  });

  test("the server ending the call while the microphone is being switched on says why and stays ended", async () => {
    const answered = held();
    mockNative.micAnswered.mockReturnValueOnce(answered.promise);
    const joining = useHuddleCallStore.getState().join("c1");
    await waitFor(() => expect(mockNative.micAnswered).toHaveBeenCalled());

    rooms[0]?.handlers.get("roomDisconnected")?.(4);
    answered.release(undefined);
    await joining;

    expect(useHuddleCallStore.getState()).toMatchObject({
      status: "idle",
      room: null,
      failure: { conversationId: "c1", message: "You were taken out of the huddle: you can no longer open this conversation" },
    });
  });

  test("Leave pressed while Android asks for the microphone does not switch it on afterwards", async () => {
    onAndroid();
    const request = jest.spyOn(PermissionsAndroid, "request").mockResolvedValueOnce(PermissionsAndroid.RESULTS.DENIED);
    await useHuddleCallStore.getState().join("c1");
    const allowed = held<PermissionStatus>();
    request.mockReturnValueOnce(allowed.promise);
    const unmuting = useHuddleCallStore.getState().toggleMic();

    useHuddleCallStore.getState().leave();
    allowed.release(PermissionsAndroid.RESULTS.GRANTED);
    await unmuting;

    expect(mockNative.micAnswered).not.toHaveBeenCalled();
    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", micOn: false });
  });

  test("a connect that fails shows its own error even when the room reports the drop first", async () => {
    mockNative.connect.mockImplementationOnce(async () => {
      rooms[0]?.handlers.get("roomDisconnected")?.(1);
      throw new Error("could not reach the voice server");
    });
    await useHuddleCallStore.getState().join("c1");

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", failure: { conversationId: "c1", message: "could not reach the voice server" } });
  });

  test("an app already in the background when the room connects leaves at once", async () => {
    Object.assign(AppState, { currentState: "background" });
    await useHuddleCallStore.getState().join("c1");

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", conversationId: null });
    expect(post).toHaveBeenCalledWith("/api/voice/c1/leave");
  });

  test("five minutes alone in the huddle leaves and says why", async () => {
    jest.useFakeTimers();
    mockNative.alone = true;
    await useHuddleCallStore.getState().join("c1");

    jest.advanceTimersByTime(5 * 60_000 - 1);
    expect(useHuddleCallStore.getState().status).toBe("connected");
    jest.advanceTimersByTime(1);

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "idle", failure: { conversationId: "c1", message: "You left after 5 minutes alone in the huddle" } });
  });

  test("someone joining a lone caller stops the countdown", async () => {
    jest.useFakeTimers();
    mockNative.alone = true;
    await useHuddleCallStore.getState().join("c1");

    rooms[0]?.remoteParticipants.set("someone", {});
    rooms[0]?.handlers.get("connected")?.();
    jest.advanceTimersByTime(5 * 60_000);

    expect(useHuddleCallStore.getState().status).toBe("connected");
  });

  test("a refused microphone joins muted, and unmuting asks again and says where to allow it", async () => {
    onAndroid();
    jest.spyOn(PermissionsAndroid, "request").mockResolvedValue(PermissionsAndroid.RESULTS.DENIED);
    await useHuddleCallStore.getState().join("c1");
    expect(useHuddleCallStore.getState()).toMatchObject({ status: "connected", micOn: false });

    await useHuddleCallStore.getState().toggleMic();

    expect(PermissionsAndroid.request).toHaveBeenCalledTimes(2);
    expect(useHuddleCallStore.getState()).toMatchObject({ status: "connected", micOn: false, failure: { conversationId: "c1", message: "Allow the microphone in Settings to talk" } });
  });

  test("Android's microphone dialog sending the app to the background keeps the call", async () => {
    onAndroid();
    const appState = appStateHandlers();
    const request = jest.spyOn(PermissionsAndroid, "request").mockResolvedValueOnce(PermissionsAndroid.RESULTS.DENIED);
    await useHuddleCallStore.getState().join("c1");
    const answered = held<PermissionStatus>();
    request.mockReturnValueOnce(answered.promise);

    const unmuting = useHuddleCallStore.getState().toggleMic();
    appState("background");
    answered.release(PermissionsAndroid.RESULTS.GRANTED);
    await unmuting;

    expect(useHuddleCallStore.getState()).toMatchObject({ status: "connected", micOn: true });
  });
});
