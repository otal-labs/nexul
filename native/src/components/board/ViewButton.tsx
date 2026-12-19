import Bookmark from "lucide-react-native/icons/bookmark";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import { Pressable } from "react-native";
import { useCSSVariable } from "uniwind";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ViewButtonProps {
  name: string | undefined;
  onPress: () => void;
}

// Outline even with a view open, as on the web: the view's name says which one is on.
export const ViewButton = ({ name, onPress }: ViewButtonProps) => {
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  return (
    <Pressable
      role="button"
      aria-label={name ? `View: ${name}` : "Views"}
      onPress={onPress}
      className="min-h-11 max-w-full shrink flex-row items-center gap-1.5 self-start rounded-md border border-input px-3.5 active:bg-accent"
    >
      <Bookmark size={14} color={String(muted)} />
      <Text numberOfLines={1} className={cn("shrink text-sm font-medium", name ? "text-foreground" : "text-muted-foreground")}>
        {name ?? "Views"}
      </Text>
      <ChevronDown size={14} color={String(muted)} />
    </Pressable>
  );
};
