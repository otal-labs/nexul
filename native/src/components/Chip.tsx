import type { ReactNode } from "react";
import { Pressable, View, type PressableProps } from "react-native";

import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ChipProps extends Omit<PressableProps, "children" | "style" | "className"> {
  // What it shows; pass children for anything other than one line of text.
  label?: string | undefined;
  leading?: ReactNode;
  children?: ReactNode;
  className?: string;
}

// One property of a record. Pressable where it can be changed, with the touch area reaching past its 28pt.
export const Chip = ({ label, leading, children, className, onPress, ...press }: ChipProps) => {
  const frame = cn("min-h-7 max-w-full flex-row items-center gap-1.5 rounded-full bg-secondary px-2.5 py-0.5", leading && "pl-1.5", className);
  const body = (
    <>
      {leading}
      {!!label && (
        <Text numberOfLines={1} className="shrink text-label font-medium">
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
    <Pressable role="button" onPress={onPress} hitSlop={{ top: 8, bottom: 8 }} className={cn(frame, "active:opacity-60")} {...press}>
      {body}
    </Pressable>
  );
};

// The properties of a record together, under its title, starting on its text's edge; action keeps the top right corner.
export const ChipWell = ({ children, action, className }: { children: ReactNode; action?: ReactNode; className?: string }) => (
  <View className={cn("mx-2.5 flex-row items-start gap-1.5 rounded-xl bg-card p-2.5", className)}>
    <View className="min-w-0 flex-1 flex-row flex-wrap gap-1.5">{children}</View>
    {action}
  </View>
);
