import type { Room } from "livekit-client";
import { AppState, PermissionsAndroid, Platform, type NativeEventSubscription } from "react-native";
import { create } from "zustand";

import { requires } from "@nexul/client-core/requires";

import { api } from "@/api/client";
import { ApiError, errorMessage } from "@/api/errors";
import { loadLiveKit, type LiveKit } from "@/lib/liveKit";

const ALONE_LEAVE_MINUTES = 5;

export type HuddleStatus = "idle" | "connecting" | "connected";

interface JoinToken {
  ws_url: string;
  token: string;
}

export type HuddleCallStore = {
  conversationId: string | null;
  status: HuddleStatus;
  micOn: boolean;
  // Why the last join or call in a thread ended without you, shown on that thread's row until the next join.
  failure: { conversationId: string; message: string } | null;
  room: Room | null;
  join: (conversationId: string) => Promise<void>;
  leave: () => void;
  toggleMic: () => Promise<void>;
};

// Android's permission dialog pauses the app, which React Native reports as the background.
let askingForMic = false;
const micAllowed = async () => {
  if (Platform.OS !== "android") return true;
  askingForMic = true;
  try {
    return (await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.RECORD_AUDIO)) === PermissionsAndroid.RESULTS.GRANTED;
  } finally {
    askingForMic = false;
  }
};

const joinFailure = (error: unknown) => {
  if (error instanceof ApiError && error.status === 400 && errorMessage(error).includes("LiveKit connector")) {
    return "Voice isn't set up: someone who manages connectors adds LiveKit";
  }
  return errorMessage(error);
};

// Any leave or newer join bumps it; each await in join re-checks it before touching state.
let joinSeq = 0;
let aloneTimer: ReturnType<typeof setTimeout> | undefined;
let audio: LiveKit["AudioSession"] | undefined;
let appState: NativeEventSubscription | undefined;

const stopAloneTimer = () => {
  clearTimeout(aloneTimer);
  aloneTimer = undefined;
};

// Tells the server at once rather than leaving a ghost until LiveKit's next report.
const hangUp = (room: Room | null, conversationId: string | null) => {
  void room?.disconnect();
  void audio?.stopAudioSession();
  if (conversationId) void requires("none", api.post(`/api/voice/${conversationId}/leave`)).catch(() => undefined);
};

// One huddle at a time, audio only: the voice channel's limits on the phone (ADR 0289).
export const useHuddleCallStore = create<HuddleCallStore>((set, get) => {
  // told is false when the server already knows better: a leave from here would take out the device that joined since.
  const drop = (told: boolean) => {
    joinSeq++;
    stopAloneTimer();
    appState?.remove();
    appState = undefined;
    const { room, conversationId, status } = get();
    if (status !== "idle") hangUp(room, told ? conversationId : null);
    set({ conversationId: null, status: "idle", micOn: false, room: null });
  };
  const end = (conversationId: string, message: string, told = true) => {
    drop(told);
    set({ failure: { conversationId, message } });
  };

  return {
    conversationId: null,
    status: "idle",
    micOn: false,
    failure: null,
    room: null,

    join: async (conversationId) => {
      const prev = get();
      if (prev.conversationId === conversationId && prev.status !== "idle") return;
      prev.leave();
      const seq = ++joinSeq;
      set({ conversationId, status: "connecting", failure: null });
      let livekit: LiveKit;
      try {
        livekit = await loadLiveKit();
      } catch {
        if (seq === joinSeq) end(conversationId, "Update Nexul to join huddles from your phone");
        return;
      }
      audio = livekit.AudioSession;
      try {
        const token = await requires("none", api.post<JoinToken>(`/api/voice/${conversationId}/token`));
        const mic = await micAllowed();
        if (seq !== joinSeq) return;
        const room = new livekit.livekit.Room();
        const { RoomEvent, DisconnectReason } = livekit.livekit;
        const watchAlone = () => {
          if (seq !== joinSeq) return;
          if (room.remoteParticipants.size > 0) return stopAloneTimer();
          aloneTimer ??= setTimeout(() => end(conversationId, `You left after ${ALONE_LEAVE_MINUTES} minutes alone in the huddle`), ALONE_LEAVE_MINUTES * 60_000);
        };
        room.on(RoomEvent.ParticipantConnected, watchAlone);
        room.on(RoomEvent.ParticipantDisconnected, watchAlone);
        room.on(RoomEvent.Disconnected, (reason) => {
          // A connect that fails also fires this, before the room is held; the catch below shows its error.
          if (seq !== joinSeq || get().room !== room) return;
          if (reason === DisconnectReason.DUPLICATE_IDENTITY) return end(conversationId, "You joined this huddle on another device", false);
          const removed = reason === DisconnectReason.PARTICIPANT_REMOVED;
          end(conversationId, removed ? "You were taken out of the huddle: you can no longer open this conversation" : "The huddle disconnected");
        });
        await livekit.AudioSession.startAudioSession();
        if (seq !== joinSeq) {
          // Leave's stop ran before this start finished; a newer join owns the session and keeps it.
          if (get().status === "idle") void livekit.AudioSession.stopAudioSession();
          return;
        }
        await room.connect(token.ws_url, token.token);
        if (seq !== joinSeq) return void room.disconnect();
        // Held before the microphone, so leaving while it is being switched on hangs up too.
        set({ room });
        if (mic) await room.localParticipant.setMicrophoneEnabled(true).catch(() => undefined);
        if (seq !== joinSeq) return;
        set({ status: "connected", micOn: room.localParticipant.isMicrophoneEnabled });
        watchAlone();
        // A backgrounded phone's microphone goes silent, so it leaves rather than sit in the call for everyone else.
        appState = AppState.addEventListener("change", (state) => {
          if (state === "background" && !askingForMic) get().leave();
        });
        if (AppState.currentState === "background") get().leave();
      } catch (error) {
        if (seq === joinSeq) end(conversationId, joinFailure(error));
      }
    },

    leave: () => drop(true),

    toggleMic: async () => {
      const { room, micOn } = get();
      if (!room) return;
      const allowed = micOn || (await micAllowed());
      if (get().room !== room) return;
      if (!allowed) {
        set({ failure: { conversationId: get().conversationId ?? "", message: "Allow the microphone in Settings to talk" } });
        return;
      }
      await room.localParticipant.setMicrophoneEnabled(!micOn).catch(() => undefined);
      if (get().room !== room) return;
      set({ micOn: room.localParticipant.isMicrophoneEnabled });
    },
  };
});
