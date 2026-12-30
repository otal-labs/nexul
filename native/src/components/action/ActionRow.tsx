import type { ActionGate } from "@nexul/client-core/actionState";

import { Row } from "@/components/Row";
import { Lock, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useActionState } from "@/hooks/useActionState";

interface ActionRowProps extends ActionGate {
  icon: Glyph;
  name: string;
  sub?: string | undefined;
  disabled?: boolean;
  onPress: () => void;
}

// One act of an action sheet; a locked one stays readable and says why on its second line.
export const ActionRow = ({ icon, name, sub, disabled = false, onPress, ...gate }: ActionRowProps) => {
  const action = useActionState(gate);
  return (
    <>
      {action.state === "live" && (
        <Row inset leading={<Icon as={icon} className="size-[21px] text-soft-foreground" />} title={name} sub={sub} aria-label={name} accessibilityHint={sub} disabled={disabled} onPress={onPress} />
      )}
      {action.state === "locked" && (
        <Row
          inset
          quiet
          leading={<Icon as={Lock} className="size-[21px] text-muted-foreground" />}
          title={name}
          sub={action.reason}
          aria-label={name}
          aria-disabled
          accessibilityHint={action.reason}
          onPress={() => undefined}
        />
      )}
    </>
  );
};
