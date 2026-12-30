import { Row } from "@/components/Row";
import type { Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";

interface SettingsRowProps {
  label: string;
  meta?: string;
  icon?: Glyph;
  onPress: () => void;
}

// A row inside a settings well: a quiet glyph, the label, its current value, a chevron.
export const SettingsRow = ({ label, meta, icon, onPress }: SettingsRowProps) => (
  <Row inset chevron leading={icon && <Icon as={icon} className="size-[21px] text-soft-foreground" />} title={label} trailing={meta} onPress={onPress} />
);
