import { View } from "react-native";

import type { Meeting, Reply } from "@nexul/client-core/calendar";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { FLOAT } from "@/components/ui/capsule";
import { Check, X } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useReplyToMeeting } from "@/hooks/CalendarHooks";
import { cn } from "@/lib/utils";

type Answer = Exclude<Reply, "pending">;

const ANSWERS = [
  { value: "declined", label: "Decline", icon: X },
  { value: "accepted", label: "Accept", icon: Check },
] as const satisfies { value: Answer; label: string; icon: typeof Check }[];

interface MeetingReplyBarProps {
  meeting: Meeting;
  userId: string;
  reply: Reply;
}

// The invitee's answer, within a thumb's reach; it covers every occurrence of a repeating meeting. Accept is the ember until
// there is an answer; the one given then wears its mark, and pressing it again does nothing.
export const MeetingReplyBar = ({ meeting, userId, reply }: MeetingReplyBarProps) => {
  const { mutate, error } = useReplyToMeeting(meeting.id, userId);
  return (
    <View pointerEvents="box-none" className="min-w-0 flex-1 gap-2">
      {error && <ErrorDisplay error={error} className={cn("rounded-2xl px-4 py-2.5", FLOAT)} />}
      <View className="flex-row gap-2.5">
        {ANSWERS.map(({ value, label, icon }) => {
          const asked = reply === "pending" && value === "accepted";
          const chosen = reply === value;
          return (
            <Button
              key={value}
              variant={asked ? "default" : "outline"}
              className={cn("h-[58px] flex-1", !asked && FLOAT)}
              accessibilityState={{ selected: chosen }}
              onPress={() => !chosen && mutate(value)}
            >
              {chosen && <Icon as={icon} className="size-[18px]" />}
              <Text className={cn(reply !== "pending" && !chosen && "text-muted-foreground")}>{label}</Text>
            </Button>
          );
        })}
      </View>
    </View>
  );
};
