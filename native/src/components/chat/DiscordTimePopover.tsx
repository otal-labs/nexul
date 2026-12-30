import { createEventInCalendarAsync } from "expo-calendar/legacy";
import { useContext } from "react";
import { Modal, Pressable, useWindowDimensions, View } from "react-native";

import { fullDiscordTime, type DiscordTime } from "@nexul/client-core/discordTime";

import { CalendarTitleContext } from "@/components/chat/calendarTitle";
import { CopyButton } from "@/components/CopyButton";
import { Button } from "@/components/ui/button";
import { FLOAT } from "@/components/ui/capsule";
import { CalendarPlus } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { popoverPlace } from "@/lib/popoverPlace";
import { cn } from "@/lib/utils";

export interface PressPoint {
  x: number;
  y: number;
}

export interface OpenTime {
  time: DiscordTime;
  at: PressPoint | null;
}

interface DiscordTimePopoverProps {
  open: OpenTime | null;
  onClose: () => void;
}

const POPOVER_WIDTH = 288;
const MARGIN = 16;
const HOUR_MS = 60 * 60 * 1000;

// The system's own new-event screen, which needs no calendar permission, holding a one-hour event at the instant.
const addToCalendar = (date: Date, title: string, onDone: () => void) =>
  createEventInCalendarAsync({ title, startDate: date, endDate: new Date(date.getTime() + HOUR_MS) })
    .catch((error: unknown) => console.warn("time code: calendar dialog failed", error))
    .finally(onDone);

const TimeActions = ({ time, onClose }: { time: DiscordTime; onClose: () => void }) => {
  const title = useContext(CalendarTitleContext);
  return (
    <View className="gap-2 pt-1.5">
      <CopyButton value={time.code} what="time code" label="Copy code" />
      <Button variant="outline" size="sm" onPress={() => addToCalendar(time.date, title, onClose)}>
        <Icon as={CalendarPlus} className="size-4" />
        <Text>Add to calendar</Text>
      </Button>
    </View>
  );
};

// By the finger when the tap says where it landed, else a third of the way down.
export const DiscordTimePopover = ({ open, onClose }: DiscordTimePopoverProps) => {
  const { width: windowWidth, height: windowHeight } = useWindowDimensions();
  const width = Math.min(POPOVER_WIDTH, windowWidth - 2 * MARGIN);
  const at = open?.at;
  const left = at ? Math.min(Math.max(MARGIN, at.x - width / 2), windowWidth - MARGIN - width) : (windowWidth - width) / 2;
  const place = at ? popoverPlace(at.y - 16, at.y + 16, windowHeight) : { top: windowHeight / 3 };
  return (
    <Modal visible={open !== null} transparent animationType="fade" onRequestClose={onClose}>
      <Pressable role="button" aria-label="Close" className="flex-1" onPress={onClose}>
        {open && (
          <View
            accessibilityViewIsModal
            onStartShouldSetResponder={() => true}
            className={cn("absolute gap-1.5 rounded-2xl p-4", FLOAT)}
            style={{ ...place, left, width }}
          >
            <Text className="text-body font-medium">{fullDiscordTime(open.time.date)}</Text>
            <Text selectable className="font-mono text-row">
              {open.time.code}
            </Text>
            <TimeActions time={open.time} onClose={onClose} />
          </View>
        )}
      </Pressable>
    </Modal>
  );
};
