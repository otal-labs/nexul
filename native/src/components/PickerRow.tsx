import type { ReactNode } from "react";
import { Pressable } from "react-native";
import { useCSSVariable } from "uniwind";

import { Check } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { haptics } from "@/lib/haptics";
import { titleLines } from "@/lib/titleLines";
import { cn } from "@/lib/utils";

interface PickerRowProps {
  label: string;
  selected: boolean;
  onPress: () => void;
  leading?: ReactNode;
  meta?: string;
  disabled?: boolean;
}

// One choice in a sheet; the current one is the selection, so its check is the ember.
export const PickerRow = ({ label, selected, onPress, leading, meta, disabled = false }: PickerRowProps) => {
  const [brand] = useCSSVariable(["--color-brand"]);
  return (
    <Pressable
      role="radio"
      aria-checked={selected}
      disabled={disabled}
      onPress={() => {
        // Tapping the current choice only closes the sheet, which is navigation, not a selection.
        if (!selected) haptics.selection();
        onPress();
      }}
      className={cn("min-h-[50px] flex-row items-center gap-3 px-5 py-2 active:bg-accent", disabled && "opacity-50")}
    >
      {leading}
      <Text numberOfLines={titleLines()} className="min-w-0 flex-1 text-body font-medium">
        {label}
      </Text>
      {meta && <Text className="text-row tabular-nums text-muted-foreground">{meta}</Text>}
      {selected && <Check size={20} color={String(brand)} />}
    </Pressable>
  );
};
