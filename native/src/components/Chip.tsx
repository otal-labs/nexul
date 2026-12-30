import type { ReactNode } from "react";
import { Pressable, View, type PressableProps } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ChipProps extends Omit<PressableProps, "children" | "style" | "className"> {
  // What it shows; pass children for anything other than one line of text.
  label?: string | undefined;
  leading?: ReactNode;
  children?: ReactNode;
  // Nothing set yet: its glyph alone, named for a screen reader by aria-label.
  ghost?: boolean;
  className?: string;
}

// One property of a record. Pressable where it can be changed, with the touch area reaching past its 32pt.
export const Chip = ({ label, leading, children, ghost = false, className, onPress, ...press }: ChipProps) => {
  const frame = cn("min-h-8 max-w-full flex-row items-center gap-1.5 rounded-full px-3 py-1", leading && "pl-2", ghost ? "px-2" : "bg-secondary", className);
  const body = (
    <>
      {leading}
      {!!label && !(ghost && leading) && (
        <Text numberOfLines={1} className={cn("shrink text-label font-medium", ghost && "text-muted-foreground")}>
          {label}
        </Text>
      )}
      {children}
    </>
  );
  const spoken = press["aria-label"];
  if (!onPress)
    return (
      <View accessible={!!spoken} aria-label={spoken} className={frame}>
        {body}
      </View>
    );
  return (
    <Pressable role="button" onPress={onPress} hitSlop={{ top: 6, bottom: 6 }} className={cn(frame, "active:opacity-60")} {...press}>
      {body}
    </Pressable>
  );
};

// The properties of a record together, under its title, reaching 8pt past the text column.
export const ChipWell = ({ children, className }: { children: ReactNode; className?: string }) => (
  <View className={cn("mx-4 flex-row flex-wrap gap-2 rounded-xl bg-card p-2.5", className)}>{children}</View>
);
