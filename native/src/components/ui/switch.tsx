import { useEffect } from "react";
import { Pressable, View, type PressableProps } from "react-native";
import Animated, { useAnimatedStyle, useSharedValue, withSpring } from "react-native-reanimated";

import { settle } from "@/lib/motion";
import { cn } from "@/lib/utils";

const TRAVEL = 20;

interface SwitchProps extends Omit<PressableProps, "children" | "style" | "className" | "onPress" | "role"> {
  checked: boolean;
  onChange: (checked: boolean) => void;
}

// On or off: the knob slides and the track takes the ember, the same on both platforms.
export const Switch = ({ checked, onChange, disabled, ...props }: SwitchProps) => {
  const on = useSharedValue(checked ? 1 : 0);
  useEffect(() => on.set(withSpring(checked ? 1 : 0, settle)), [on, checked]);
  const ember = useAnimatedStyle(() => ({ opacity: Math.min(1, Math.max(0, on.get())) }));
  const knob = useAnimatedStyle(() => ({ transform: [{ translateX: on.get() * TRAVEL }] }));
  return (
    <Pressable role="switch" aria-checked={checked} aria-disabled={!!disabled} disabled={disabled} hitSlop={10} onPress={() => onChange(!checked)} {...props}>
      <View className={cn("h-7 w-12 justify-center overflow-hidden rounded-full bg-input px-0.5", disabled && "opacity-50")}>
        <Animated.View style={ember} className="absolute inset-0 bg-brand" />
        <Animated.View style={knob} className="size-6 rounded-full bg-white" />
      </View>
    </Pressable>
  );
};
