import { Pressable } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface SwitchChipProps {
  label: string;
  // What the switch does, when the short label alone doesn't say it.
  name: string;
  on: boolean;
  onToggle: () => void;
}

// A checked control, so on it takes the ember; off it is an outline chip.
export const SwitchChip = ({ label, name, on, onToggle }: SwitchChipProps) => (
  <Pressable
    role="switch"
    aria-label={name}
    aria-checked={on}
    onPress={onToggle}
    className={cn("min-h-11 justify-center self-start rounded-md border px-3.5", on ? "border-brand bg-brand" : "border-input active:bg-accent")}
  >
    <Text className={cn("text-sm font-medium", on ? "text-brand-foreground" : "text-muted-foreground")}>{label}</Text>
  </Pressable>
);
