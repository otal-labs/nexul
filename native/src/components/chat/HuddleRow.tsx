import Headphones from "lucide-react-native/icons/headphones";
import Mic from "lucide-react-native/icons/mic";
import MicOff from "lucide-react-native/icons/mic-off";
import { useEffect } from "react";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";
import { useShallow } from "zustand/react/shallow";

import { roomNames } from "@nexul/client-core/voice";

import { PersonAvatar } from "@/components/PersonAvatar";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useHuddleOccupants, useMayHuddle } from "@/hooks/VoiceHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import type { VoiceOccupant } from "@/models/Voice";
import { useHuddleCallStore } from "@/stores/huddleCallStore";

const Avatars = ({ occupants }: { occupants: VoiceOccupant[] }) => {
  const lookup = usePersonLookup(useCurrentWorkspaceId());
  return (
    <View className="flex-row">
      {occupants.slice(0, 3).map((o, i) => {
        const person = lookup(o.identity);
        return (
          <PersonAvatar
            key={o.identity}
            person={person.display_name ? person : { ...person, display_name: o.name }}
            size={24}
            className={i > 0 ? "-ml-2 border-2 border-card" : "border-2 border-card"}
          />
        );
      })}
    </View>
  );
};

// The thread's huddle: who is in it, and joining, muting and leaving from the phone.
export const HuddleRow = ({ conversationId }: { conversationId: string }) => {
  const occupants = useHuddleOccupants(conversationId);
  const mayJoin = useMayHuddle(conversationId);
  const call = useHuddleCallStore(
    useShallow((s) => ({
      status: s.conversationId === conversationId ? s.status : "idle",
      micOn: s.micOn,
      failure: s.failure?.conversationId === conversationId ? s.failure.message : undefined,
      join: s.join,
      leave: s.leave,
      toggleMic: s.toggleMic,
    })),
  );
  const [muted, foreground] = useCSSVariable(["--color-muted-foreground", "--color-foreground"]);
  // The phone has no call bar outside the thread, so closing the thread ends your part in its huddle.
  useEffect(
    () => () => {
      if (useHuddleCallStore.getState().conversationId === conversationId) useHuddleCallStore.getState().leave();
    },
    [conversationId],
  );
  const names = roomNames(occupants.map((o) => o.name));
  const shown = call.status !== "idle" || occupants.length > 0;
  return (
    <>
      {shown && (
        <View className="mx-4 mt-2 flex-row flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-border bg-card px-3 py-2.5">
          {call.status === "connecting" && <Headphones color={String(muted)} size={20} />}
          {call.status !== "connecting" && <Avatars occupants={occupants} />}
          <View className="min-w-40 flex-1">
            <Text numberOfLines={1} className="text-row font-medium">
              {call.status === "connecting" ? "Joining the huddle…" : names}
            </Text>
            {call.status !== "connecting" && (
              <Text className="text-xs text-muted-foreground">{call.status === "connected" ? "You're in the huddle" : "In a huddle"}</Text>
            )}
          </View>
          <View className="flex-row items-center gap-2">
            {call.status === "connected" && (
              <Pressable
                role="button"
                aria-label={call.micOn ? "Mute" : "Unmute"}
                onPress={() => void call.toggleMic()}
                className="h-11 w-11 items-center justify-center rounded-md border border-input active:bg-accent"
              >
                {call.micOn ? <Mic color={String(foreground)} size={18} /> : <MicOff color={String(muted)} size={18} />}
              </Pressable>
            )}
            {call.status === "idle" && mayJoin && (
              <Button size="sm" onPress={() => void call.join(conversationId)}>
                <Text>Join</Text>
              </Button>
            )}
            {call.status === "connecting" && (
              <Button size="sm" variant="ghost" onPress={call.leave}>
                <Text>Cancel</Text>
              </Button>
            )}
            {call.status === "connected" && (
              <Button size="sm" variant="destructive" onPress={call.leave}>
                <Text>Leave</Text>
              </Button>
            )}
          </View>
        </View>
      )}
      {call.failure && <Text className="mx-4 mt-2 text-row text-destructive">{call.failure}</Text>}
    </>
  );
};

// The header's way into a huddle, while nobody is in it yet; the row's Join takes over once someone is.
export const HuddleStartButton = ({ conversationId }: { conversationId: string }) => {
  const occupants = useHuddleOccupants(conversationId);
  const mayJoin = useMayHuddle(conversationId);
  const idle = useHuddleCallStore((s) => s.conversationId !== conversationId || s.status === "idle");
  const join = useHuddleCallStore((s) => s.join);
  const [foreground] = useCSSVariable(["--color-foreground"]);
  if (!mayJoin || !idle || occupants.length > 0) return null;
  return (
    <Pressable role="button" aria-label="Start a huddle" onPress={() => void join(conversationId)} className="h-11 w-11 items-center justify-center rounded-md active:bg-accent">
      <Headphones color={String(foreground)} size={20} />
    </Pressable>
  );
};
