import { create } from "zustand";
import { toast } from "sonner";
import type { Room } from "livekit-client";

import { requires } from "@nexul/client-core/requires";

import { api, errorMessage } from "@/api/client";
import { isVoiceNotConfiguredError, type VoiceJoinToken } from "@/models/Voice";
import { useJoinMutedStore } from "@/stores/joinMutedStore";

const ALONE_LEAVE_MINUTES = 5;

export type VoiceCallStatus = "idle" | "connecting" | "connected" | "not_configured" | "error";

// Connection lifecycle is imperative async work driven from LiveKit's callbacks, so it lives in store actions (F5).
export type VoiceCallStore = {
  activeConversationId: string | null;
  activeChannelName: string;
  /** Why the last call ended by itself, shown where the call was until the person rejoins or moves on. */
  leftAlone: { conversationId: string; reason: string } | null;
  status: VoiceCallStatus;
  /** Wall-clock ms the call reached connected; null otherwise. */
  connectedAt: number | null;
  room: Room | null;
  error: string | undefined;
  micEnabled: boolean;
  cameraEnabled: boolean;
  screenShareEnabled: boolean;
  /** The stage hidden behind one row, until the call ends. */
  stageCollapsed: boolean;
  join: (conversationId: string, channelName: string) => Promise<void>;
  /** Hangs up at once; settles when the server has been told. */
  leave: () => Promise<void>;
  clearLeftAlone: (conversationId: string) => void;
  retry: () => void;
  toggleMic: () => Promise<void>;
  toggleCamera: () => Promise<void>;
  toggleScreenShare: () => Promise<void>;
  toggleStageCollapsed: () => void;
};

// Monotonic guard: any teardown or newer join bumps it; every await in join() re-checks before touching state.
let joinSeq = 0;

// Running while the local participant is the only one in the room; leaving it running past a teardown would end the next call.
let aloneTimer: ReturnType<typeof setTimeout> | undefined;
const stopAloneTimer = () => {
  clearTimeout(aloneTimer);
  aloneTimer = undefined;
};

// Best-effort teardown: tell the server immediately instead of ghosting until the next presence poll.
const disconnectRoom = async (room: Room | null, conversationId: string | null) => {
  void room?.disconnect();
  if (conversationId) await requires("none", api.post(`/api/voice/${conversationId}/leave`)).catch(() => undefined);
};

const sending = ({ localParticipant }: Room) => ({
  micEnabled: localParticipant.isMicrophoneEnabled,
  cameraEnabled: localParticipant.isCameraEnabled,
  screenShareEnabled: localParticipant.isScreenShareEnabled,
});

// A refused device or a cancelled picker rejects, so the buttons read what the room sends instead of what was asked.
const toggle = async (change: (me: Room["localParticipant"]) => Promise<unknown>) => {
  const { room } = useVoiceCallStore.getState();
  if (!room) return;
  await change(room.localParticipant).catch(() => undefined);
  if (useVoiceCallStore.getState().room === room) useVoiceCallStore.setState(sending(room));
};

export const useVoiceCallStore = create<VoiceCallStore>((set, get) => ({
  activeConversationId: null,
  activeChannelName: "",
  leftAlone: null,
  status: "idle",
  connectedAt: null,
  room: null,
  error: undefined,
  micEnabled: false,
  cameraEnabled: false,
  screenShareEnabled: false,
  stageCollapsed: false,

  join: async (conversationId, channelName) => {
    const prev = get();
    const alreadyOn = prev.activeConversationId === conversationId;
    if (alreadyOn && (prev.status === "connected" || prev.status === "connecting")) return;
    const seq = ++joinSeq;
    stopAloneTimer();
    void disconnectRoom(prev.room, prev.room ? prev.activeConversationId : null);
    set({ activeConversationId: conversationId, activeChannelName: channelName, leftAlone: null, status: "connecting", connectedAt: null, room: null, error: undefined, stageCollapsed: false });
    try {
      const [{ data }, livekit] = await Promise.all([
        requires("none", api.post<VoiceJoinToken>(`/api/voice/${conversationId}/token`)),
        import("livekit-client"),
      ]);
      // livekit-client logs connection/track chatter at info by default — noise in the app console.
      livekit.setLogLevel("warn");
      if (seq !== joinSeq) return;
      const room = new livekit.Room();
      // Remote participant count, not reconnect events, decides "alone", so a reconnect neither resets nor fires it.
      const watchAlone = () => {
        if (seq !== joinSeq) return;
        if (room.remoteParticipants.size > 0) {
          stopAloneTimer();
          return;
        }
        aloneTimer ??= setTimeout(() => {
          const reason = `You left ${channelName} after ${ALONE_LEAVE_MINUTES} minutes alone in the call.`;
          void get().leave();
          set({ leftAlone: { conversationId, reason } });
          toast(reason);
        }, ALONE_LEAVE_MINUTES * 60_000);
      };
      room.on(livekit.RoomEvent.ParticipantConnected, watchAlone);
      room.on(livekit.RoomEvent.ParticipantDisconnected, watchAlone);
      room.on(livekit.RoomEvent.Disconnected, (reason) => {
        if (seq !== joinSeq) return; // an intentional leave/rejoin already handled state
        // A connect that fails also fires this, before the room is held; its catch below shows the error instead.
        if (get().room !== room) return;
        joinSeq++;
        stopAloneTimer();
        set({ activeConversationId: null, status: "idle", connectedAt: null, room: null });
        // The server takes out of a call whoever can no longer open its conversation.
        if (reason === livekit.DisconnectReason.PARTICIPANT_REMOVED) {
          toast.error("You were taken out of the call: you can no longer open this conversation");
          return;
        }
        if (reason !== livekit.DisconnectReason.CLIENT_INITIATED) {
          toast.error("Disconnected from the voice call");
        }
      });
      // The browser ends a share from its own bar, an unplugged microphone is muted for you, and a reconnect publishes every track again.
      const readSending = () => {
        if (get().room === room) set(sending(room));
      };
      room.on(livekit.RoomEvent.LocalTrackPublished, readSending);
      room.on(livekit.RoomEvent.LocalTrackUnpublished, readSending);
      room.on(livekit.RoomEvent.TrackMuted, readSending);
      room.on(livekit.RoomEvent.TrackUnmuted, readSending);
      await room.connect(data.ws_url, data.token);
      if (seq !== joinSeq) {
        room.disconnect();
        return;
      }
      // Held before the microphone prompt, so leaving while it is still open hangs up too.
      set({ room });
      if (!useJoinMutedStore.getState().joinMuted) await room.localParticipant.setMicrophoneEnabled(true).catch(() => undefined);
      if (seq !== joinSeq) return;
      set({
        status: "connected",
        connectedAt: Date.now(),
        ...sending(room),
      });
      watchAlone();
    } catch (err) {
      if (seq !== joinSeq) return;
      set({ status: isVoiceNotConfiguredError(err) ? "not_configured" : "error", error: errorMessage(err) });
    }
  },

  leave: () => {
    joinSeq++;
    stopAloneTimer();
    const { room, activeConversationId } = get();
    const told = disconnectRoom(room, activeConversationId);
    set({
      activeConversationId: null,
      status: "idle",
      connectedAt: null,
      room: null,
      error: undefined,
      micEnabled: false,
      cameraEnabled: false,
      screenShareEnabled: false,
      stageCollapsed: false,
    });
    return told;
  },

  clearLeftAlone: (conversationId) => {
    if (get().leftAlone?.conversationId === conversationId) set({ leftAlone: null });
  },

  retry: () => {
    const { activeConversationId, activeChannelName } = get();
    if (activeConversationId) void get().join(activeConversationId, activeChannelName);
  },

  toggleMic: () => toggle((me) => me.setMicrophoneEnabled(!me.isMicrophoneEnabled)),
  toggleCamera: () => toggle((me) => me.setCameraEnabled(!me.isCameraEnabled)),
  toggleScreenShare: () => toggle((me) => me.setScreenShareEnabled(!me.isScreenShareEnabled)),

  toggleStageCollapsed: () => set((s) => ({ stageCollapsed: !s.stageCollapsed })),
}));
