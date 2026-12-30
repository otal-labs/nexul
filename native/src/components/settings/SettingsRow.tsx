import { Row } from "@/components/Row";
import { ChevronsUpDown, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

interface SettingsRowProps {
  label: string;
  meta?: string;
  icon?: Glyph;
  // It opens a choice over this screen, not another screen.
  picks?: boolean;
  onPress: () => void;
}

// A row of a settings group: the label, its current value, and whether a tap opens a screen or a choice.
export const SettingsRow = ({ label, meta, icon, picks = false, onPress }: SettingsRowProps) => (
  <Row
    chevron={!picks}
    leading={icon && <Icon as={icon} className="size-[21px] text-soft-foreground" />}
    title={label}
    trailing={
      <>
        {!!meta && (
          <Text numberOfLines={1} className="max-w-[60%] text-label text-muted-foreground">
            {meta}
          </Text>
        )}
        {picks && <Icon as={ChevronsUpDown} className="size-4 text-faint" />}
      </>
    }
    onPress={onPress}
  />
);
