import { hexIconColor, ticketTypeColor } from "@/components/board/ticketTypeColor";
import { Bug, FileText, FlaskConical, type Glyph, ListTodo, Milestone, Palette, Shapes, Sparkles, Wrench } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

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

// A type is its icon in the type's hue; the words beside it stay plain.
export const TicketTypeIcon = ({ name, color }: { name: string; color: string | undefined }) => (
  <Icon as={TYPE_ICONS[name.trim().toLowerCase()] ?? Shapes} className={`size-4 ${ticketTypeColor(name, color)}`} {...hexIconColor(color)} />
);
