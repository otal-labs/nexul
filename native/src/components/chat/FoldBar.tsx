import { Pressable } from "react-native";

import { ChevronDown } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

interface FoldBarProps {
  label: string;
  open: boolean;
  onToggle: () => void;
}

// Opens what a long bot post hides, then closes it again; a quiet line whose chevron turns.
export const FoldBar = ({ label, open, onToggle }: FoldBarProps) => (
  <Pressable role="button" aria-expanded={open} onPress={onToggle} hitSlop={8} className="min-h-9 flex-row items-center gap-1 self-start active:opacity-60">
    <Text className="text-row font-medium text-muted-foreground">{label}</Text>
    <Icon as={ChevronDown} className="size-3.5 text-muted-foreground" style={{ transform: [{ rotate: open ? "180deg" : "0deg" }] }} />
  </Pressable>
);
