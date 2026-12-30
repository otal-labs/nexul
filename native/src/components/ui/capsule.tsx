import type { ReactNode } from "react";
import { Pressable, View } from "react-native";
import { useCSSVariable } from "uniwind";

import type { Glyph } from "@/components/ui/glyphs";
import { cn } from "@/lib/utils";

// The one material that floats: a lighter fill, a hairline edge and a soft shadow, always fully round.
export const FLOAT = "border border-float-edge bg-float shadow-float";

export const Capsule = ({ children, className }: { children: ReactNode; className?: string }) => (
  <View className={cn("h-11 flex-row items-center rounded-full px-0.5", FLOAT, className)}>{children}</View>
);

interface CapsuleButtonProps {
  icon: Glyph;
  label: string;
  onPress: () => void;
  disabled?: boolean;
  size?: number;
  // Tinted while it is on: a filter in force.
  active?: boolean;
}

export const CapsuleButton = ({ icon: Icon, label, onPress, disabled = false, active = false, size = 21 }: CapsuleButtonProps) => {
  const [foreground, brand, faint] = useCSSVariable(["--color-foreground", "--color-brand", "--color-faint"]);
  const color = (disabled && faint) || (active && brand) || foreground;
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
      <Icon size={size} color={String(color)} />
    </Pressable>
  );
};
