import { View } from "react-native";
import Animated from "react-native-reanimated";

import { useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface OrbitProps {
  size: number;
  // Something is under way: the satellites turn and one is the ember. Still and grey otherwise.
  live?: boolean;
  className?: string;
}

// A keyframe loop, so the turn runs on the UI thread with no JavaScript per frame.
const TURN = {
  animationName: { to: { transform: [{ rotate: "360deg" }] } },
  animationDuration: "2.4s",
  animationTimingFunction: "linear",
  animationIterationCount: "infinite",
} as const;

// The app's own mark, drawn with views: a ring, its core and two satellites on the diagonal.
export const Orbit = ({ size, live = false, className }: OrbitProps) => {
  const reduced = useReducedMotion();
  const ring = size * 0.74;
  const line = Math.max(1.25, size * 0.075);
  const core = size * 0.24;
  const moon = size * 0.25;
  // Where a satellite's box starts for its centre to sit on the ring at 45 degrees.
  const off = size / 2 - (ring / 2 - line / 2) * Math.SQRT1_2 - moon / 2;
  const ink = live ? "bg-foreground" : "bg-muted-foreground";
  return (
    <View aria-hidden importantForAccessibility="no-hide-descendants" style={{ width: size, height: size }} className={cn("items-center justify-center", className)}>
      <View style={{ width: ring, height: ring, borderWidth: line, borderRadius: ring / 2 }} className={cn("absolute", live ? "border-foreground" : "border-muted-foreground")} />
      <View style={{ width: core, height: core, borderRadius: core / 2 }} className={ink} />
      <Animated.View style={[{ position: "absolute", width: size, height: size }, live && !reduced && TURN]}>
        <View style={{ position: "absolute", left: off, top: off, width: moon, height: moon, borderRadius: moon / 2 }} className={live ? "bg-brand" : ink} />
        <View style={{ position: "absolute", right: off, bottom: off, width: moon, height: moon, borderRadius: moon / 2 }} className={ink} />
      </Animated.View>
    </View>
  );
};
