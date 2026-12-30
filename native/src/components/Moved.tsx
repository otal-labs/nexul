import { useEffect, useRef, type ReactNode } from "react";
import Animated, { useAnimatedStyle, useSharedValue, withSpring } from "react-native-reanimated";

import { settle, useReducedMotion } from "@/lib/motion";

// A status mark that pops once when what it says changes while it is on screen, never as the screen opens.
export const Moved = ({ on, children }: { on: string; children: ReactNode }) => {
  const reduced = useReducedMotion();
  const scale = useSharedValue(1);
  const shown = useRef(on);
  useEffect(() => {
    if (shown.current === on) return;
    shown.current = on;
    if (reduced) return;
    scale.set(0.8);
    scale.set(withSpring(1, settle));
  }, [on, reduced, scale]);
  const style = useAnimatedStyle(() => ({ transform: [{ scale: scale.get() }] }));
  return <Animated.View style={style}>{children}</Animated.View>;
};
