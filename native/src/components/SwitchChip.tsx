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

// A filter that is on or off: ink on the ground when on, the quiet fill when off.
export const SwitchChip = ({ label, name, on, onToggle }: SwitchChipProps) => (
  <Pressable
    role="switch"
    aria-label={name}
    aria-checked={on}
    onPress={onToggle}
    hitSlop={{ top: 4, bottom: 4 }}
    className={cn("min-h-9 justify-center self-start rounded-full px-4", on ? "bg-primary" : "bg-secondary active:opacity-60")}
  >
    <Text className={cn("text-label font-medium", on ? "text-primary-foreground" : "text-soft-foreground")}>{label}</Text>
  </Pressable>
);
