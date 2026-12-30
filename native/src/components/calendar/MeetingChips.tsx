import { Linking } from "react-native";

import { isCancelled, lastRepeatDay, REPEAT_LABELS, type Meeting, type Reply } from "@nexul/client-core/calendar";
import { personLabel } from "@nexul/client-core/person";

import { Chip, ChipWell } from "@/components/Chip";
import { Moved } from "@/components/Moved";
import { PersonAvatar } from "@/components/PersonAvatar";
import { CalendarDays, CalendarX, CircleCheck, CircleDashed, CircleX, ExternalLink, Headphones, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useMeetingPlace } from "@/hooks/CalendarHooks";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import { formatDayLabel } from "@/lib/time";
import { cn } from "@/lib/utils";

export const REPLY_MARK: Record<Reply, { icon: Glyph; ink: string }> = {
  pending: { icon: CircleDashed, ink: "text-muted-foreground" },
  accepted: { icon: CircleCheck, ink: "text-success" },
  declined: { icon: CircleX, ink: "text-destructive" },
};

const YOURS: Record<Reply, string> = { pending: "You haven't replied", accepted: "You accepted", declined: "You declined" };

const PlaceChip = ({ meeting }: { meeting: Meeting }) => {
  const place = useMeetingPlace(meeting);
  if (!place) return null;
  const { label, url } = place;
  return (
    <Chip
      leading={<Icon as={url ? ExternalLink : Headphones} className="size-4 text-muted-foreground" />}
      label={label}
      aria-label={`Where, ${label}`}
      {...(url && { role: "link" as const, "aria-label": `Open ${label}`, onPress: () => void Linking.openURL(url) })}
    />
  );
};

const repeatText = (meeting: Meeting) => {
  const lastDay = lastRepeatDay(meeting);
  return lastDay ? `${REPEAT_LABELS[meeting.repeats]} until ${formatDayLabel(lastDay.toISOString())}` : REPEAT_LABELS[meeting.repeats];
};

// Where it is, how often, who called it and what the viewer answered; a meeting that is one time, or nowhere yet, just doesn't say so.
export const MeetingChips = ({ meeting, reply }: { meeting: Meeting; reply: Reply | undefined }) => {
  const organiser = usePersonLookup(meeting.workspace_id)(meeting.organiser_id);
  return (
    <ChipWell>
      {isCancelled(meeting) && <Chip leading={<Icon as={CalendarX} className="size-4 text-destructive" />} label="Cancelled" />}
      {reply && (
        <Chip
          leading={
            <Moved on={reply}>
              <Icon as={REPLY_MARK[reply].icon} className={cn("size-4", REPLY_MARK[reply].ink)} />
            </Moved>
          }
          label={YOURS[reply]}
        />
      )}
      <PlaceChip meeting={meeting} />
      {meeting.repeats !== "none" && (
        <Chip leading={<Icon as={CalendarDays} className="size-4 text-muted-foreground" />} label={repeatText(meeting)} aria-label={`Repeats, ${repeatText(meeting)}`} />
      )}
      <Chip leading={<PersonAvatar person={organiser} size={20} />} label={personLabel(organiser)} aria-label={`Organiser, ${personLabel(organiser)}`}>
        <Text className="text-label text-muted-foreground">organiser</Text>
      </Chip>
    </ChipWell>
  );
};
