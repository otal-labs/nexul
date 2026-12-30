import { View } from "react-native";

import { AgendaItemRow } from "@/components/calendar/AgendaItemRow";
import { SectionHead } from "@/components/SectionHead";
import type { AgendaDay, AgendaItem } from "@/lib/agenda";

const itemKey = (item: AgendaItem) => (item.kind === "due" ? `due:${item.ticket.id}` : `${item.occurrence.meeting_id}:${item.occurrence.slot}`);

export const AgendaDaySection = ({ day }: { day: AgendaDay }) => (
  <View className="pb-2">
    <SectionHead className="px-5 pb-1.5 pt-4">{day.label}</SectionHead>
    {day.items.map((item) => (
      <AgendaItemRow key={itemKey(item)} item={item} />
    ))}
  </View>
);
