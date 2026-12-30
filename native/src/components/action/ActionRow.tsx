import type { ReactNode } from "react";
import { View } from "react-native";

import type { ActionGate } from "@nexul/client-core/actionState";

import { Row } from "@/components/Row";
import { Lock, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useActionState } from "@/hooks/useActionState";

interface ActionRowProps extends ActionGate {
  icon: Glyph;
  label: string;
  sub?: ReactNode;
  onPress: () => void;
}

// One act of a sheet: gone where the viewer may not know of it, and locked with its reason where they may.
export const ActionRow = ({ icon, label, sub, onPress, ...gate }: ActionRowProps) => {
  const action = useActionState(gate);
  return (
    <>
      {action.state === "live" && <Row inset leading={<Icon as={icon} className="size-5 text-soft-foreground" />} title={label} sub={sub} onPress={onPress} />}
      {action.state === "locked" && (
        <View accessible role="button" aria-disabled aria-label={label} accessibilityHint={action.reason}>
          <Row
            inset
            quiet
            leading={<Icon as={Lock} className="size-5 text-muted-foreground" />}
            title={label}
            sub={<Text className="text-row text-muted-foreground">{action.reason}</Text>}
          />
        </View>
      )}
    </>
  );
};
