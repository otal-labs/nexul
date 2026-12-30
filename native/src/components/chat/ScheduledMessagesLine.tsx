import { useRouter } from "expo-router";
import { Pressable } from "react-native";

import { FLOAT } from "@/components/ui/capsule";
import { CalendarClock } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchScheduledMessages } from "@/hooks/ScheduledMessageHooks";
import { cn } from "@/lib/utils";

// A line above the composer while you have messages waiting to post here; it opens them.
export const ScheduledMessagesLine = ({ conversationId }: { conversationId: string }) => {
  const router = useRouter();
  const { data: scheduled } = useFetchScheduledMessages(conversationId);
  const count = scheduled?.length ?? 0;
  const label = count === 1 ? "1 scheduled message" : `${count} scheduled messages`;
  return (
    count > 0 && (
      <Pressable
        role="button"
        aria-label={label}
        onPress={() => router.push({ pathname: "/chat/scheduled", params: { conversationId } })}
        hitSlop={{ top: 4, bottom: 4 }}
        className={cn("min-h-9 flex-row items-center gap-2 self-start rounded-full px-3.5 active:bg-float-selected", FLOAT)}
      >
        <Icon as={CalendarClock} className="size-4 text-muted-foreground" />
        <Text className="text-row font-medium text-soft-foreground">{label}</Text>
      </Pressable>
    )
  );
};
