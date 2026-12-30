import { View } from "react-native";

import { hexIconColor, ticketTypeColor } from "@/components/board/ticketTypeColor";
import { Bug, FileText, FlaskConical, type Glyph, ListTodo, Milestone, Palette, Shapes, Sparkles, Wrench } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

// The web's icon set, inferred from the type name with a generic fallback.
const TYPE_ICONS: Record<string, Glyph> = {
  task: ListTodo,
  bug: Bug,
  feature: Sparkles,
  chore: Wrench,
  docs: FileText,
  documentation: FileText,
  epic: Milestone,
  spike: FlaskConical,
  design: Palette,
};

// A type is its icon in the type hue beside plain muted text, never a filled chip.
export const TicketTypeBadge = ({ name, color }: { name: string; color: string | undefined }) => (
  <View className="flex-row items-center gap-1">
    <Icon as={TYPE_ICONS[name.trim().toLowerCase()] ?? Shapes} className={`size-3 ${ticketTypeColor(name, color)}`} {...hexIconColor(color)} />
    <Text numberOfLines={1} className="shrink text-xs font-medium text-muted-foreground">
      {name}
    </Text>
  </View>
);
