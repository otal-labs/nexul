import type { ReactNode } from "react";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import type { Glyph } from "@/components/ui/glyphs";
import { cn } from "@/lib/utils";

// The one material that floats: a lighter fill, a hairline edge and a soft shadow, always fully round.
export const FLOAT = "border border-float-edge bg-float shadow-float";

export const Capsule = ({ children }: { children: ReactNode }) => (
  <View className={cn("h-11 flex-row items-center rounded-full px-0.5", FLOAT)}>{children}</View>
);

interface CapsuleButtonProps {
  icon: Glyph;
  label: string;
  onPress: () => void;
  disabled?: boolean;
  size?: number;
}

export const CapsuleButton = ({ icon: Icon, label, onPress, disabled = false, size = 22 }: CapsuleButtonProps) => {
  const [foreground, faint] = useCSSVariable(["--color-foreground", "--color-faint"]);
  return (
    <Pressable
      role="button"
      aria-label={label}
      aria-disabled={disabled}
      disabled={disabled}
      onPress={onPress}
      hitSlop={{ top: 4, bottom: 4 }}
      className="h-10 w-10 items-center justify-center rounded-full active:bg-accent"
    >
      <Icon size={size} color={String(disabled ? faint : foreground)} />
    </Pressable>
  );
};
