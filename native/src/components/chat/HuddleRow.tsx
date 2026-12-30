import { useEffect } from "react";
import { Pressable, View } from "react-native";
import { useShallow } from "zustand/react/shallow";

import { roomNames, type VoiceOccupant } from "@nexul/client-core/voice";

import { PersonAvatar } from "@/components/PersonAvatar";
import { Button } from "@/components/ui/button";
import { CapsuleButton, FLOAT } from "@/components/ui/capsule";
import { Headphones, Mic, MicOff } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { useHuddleOccupants, useMayHuddle } from "@/hooks/VoiceHooks";
import { useCurrentWorkspaceId } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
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
            className={i > 0 ? "-ml-2 border-2 border-float" : "border-2 border-float"}
          />
        );
      })}
    </View>
  );
};

// The thread's huddle over the composer: who is in it, and joining, muting and leaving from the phone.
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
        <View className={cn("flex-row flex-wrap items-center gap-x-3 gap-y-1 rounded-2xl py-2 pl-4 pr-2", FLOAT)}>
          {call.status === "connecting" && <Icon as={Headphones} className="size-5 text-muted-foreground" />}
          {call.status !== "connecting" && <Avatars occupants={occupants} />}
          <View className="min-w-32 flex-1">
            <Text numberOfLines={1} className="text-label font-medium">
              {call.status === "connecting" ? "Joining the huddle…" : names}
            </Text>
            {call.status !== "connecting" && (
              <Text className="text-row text-muted-foreground">{call.status === "connected" ? "You're in the huddle" : "In a huddle"}</Text>
            )}
          </View>
          <View className="flex-row items-center gap-1">
            {call.status === "connected" && (
              <Pressable
                role="button"
                aria-label={call.micOn ? "Mute" : "Unmute"}
                onPress={() => void call.toggleMic()}
                className="size-11 items-center justify-center rounded-full active:bg-accent"
              >
                {call.micOn ? <Icon as={Mic} className="size-5" /> : <Icon as={MicOff} className="size-5 text-muted-foreground" />}
              </Pressable>
            )}
            {call.status === "idle" && mayJoin && (
              <Button size="sm" variant="outline" onPress={() => void call.join(conversationId)}>
                <Text>Join</Text>
              </Button>
            )}
            {call.status === "connecting" && (
              <Button size="sm" variant="ghost" onPress={call.leave}>
                <Text>Cancel</Text>
              </Button>
            )}
            {call.status === "connected" && (
              <Button size="sm" variant="outline" onPress={call.leave}>
                <Text>Leave</Text>
              </Button>
            )}
          </View>
        </View>
      )}
      {call.failure && <Text className={cn("rounded-2xl px-4 py-2.5 text-row text-destructive", FLOAT)}>{call.failure}</Text>}
    </>
  );
};

// The header's way into a huddle, while nobody is in it yet; the row's Join takes over once someone is.
export const HuddleStartButton = ({ conversationId }: { conversationId: string }) => {
  const occupants = useHuddleOccupants(conversationId);
  const mayJoin = useMayHuddle(conversationId);
  const idle = useHuddleCallStore((s) => s.conversationId !== conversationId || s.status === "idle");
  const join = useHuddleCallStore((s) => s.join);
  if (!mayJoin || !idle || occupants.length > 0) return null;
  return <CapsuleButton icon={Headphones} label="Start a huddle" onPress={() => void join(conversationId)} />;
};
