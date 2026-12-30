import { useEffect } from "react";
import { View } from "react-native";
import Animated, { Easing, useAnimatedStyle, useSharedValue, withTiming } from "react-native-reanimated";

import { useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface OrbitProps {
  size: number;
  // Something is under way: ink with an ember satellite, making one turn every few seconds. Still and grey otherwise.
  live?: boolean;
  // All ink and no ember, at rest too: on a control, where grey would read as switched off.
  plain?: boolean;
  // Turns without a stop, for a wait somebody is looking at and that ends in a moment.
  spinning?: boolean;
  className?: string;
}

const SPIN = {
  animationName: { to: { transform: [{ rotate: "360deg" }] } },
  animationDuration: "1.6s",
  animationTimingFunction: "linear",
  animationIterationCount: "infinite",
} as const;

const TURN_MS = 1_100;
const EVERY_MS = 7_000;

interface MoonsProps {
  size: number;
  live: boolean;
  plain: boolean;
}

const Moons = ({ size, live, plain }: MoonsProps) => {
  const ring = size * 0.74;
  const line = Math.max(1.25, size * 0.075);
  const moon = size * 0.25;
  // Where a satellite's box starts for its centre to sit on the ring at 45 degrees.
  const off = size / 2 - (ring / 2 - line / 2) * Math.SQRT1_2 - moon / 2;
  const ink = live ? "bg-foreground" : "bg-muted-foreground";
  return (
    <>
      <View style={{ position: "absolute", left: off, top: off, width: moon, height: moon, borderRadius: moon / 2 }} className={live && !plain ? "bg-brand" : ink} />
      <View style={{ position: "absolute", right: off, bottom: off, width: moon, height: moon, borderRadius: moon / 2 }} className={ink} />
    </>
  );
};

// A turn, then rest: a mark that never stopped had the phone draw every frame of every second a play ran, on every screen.
const Turning = ({ size, plain }: { size: number; plain: boolean }) => {
  const turn = useSharedValue(0);
  useEffect(() => {
    const go = () => {
      turn.set(0);
      turn.set(withTiming(360, { duration: TURN_MS, easing: Easing.inOut(Easing.cubic) }));
    };
    go();
    const timer = setInterval(go, EVERY_MS);
    return () => clearInterval(timer);
  }, [turn]);
  const style = useAnimatedStyle(() => ({ transform: [{ rotate: `${turn.get()}deg` }] }));
  return (
    <Animated.View style={[{ position: "absolute", width: size, height: size }, style]}>
      <Moons size={size} live plain={plain} />
    </Animated.View>
  );
};

// The app's own mark, drawn with views: a ring, its core and two satellites on the diagonal.
export const Orbit = ({ size, live = false, plain = false, spinning = false, className }: OrbitProps) => {
  const reduced = useReducedMotion();
  const lit = live || plain || spinning;
  const ring = size * 0.74;
  const core = size * 0.24;
  const box = { position: "absolute", width: size, height: size } as const;
  return (
    <View aria-hidden importantForAccessibility="no-hide-descendants" style={{ width: size, height: size }} className={cn("items-center justify-center", className)}>
      <View
        style={{ width: ring, height: ring, borderWidth: Math.max(1.25, size * 0.075), borderRadius: ring / 2 }}
        className={cn("absolute", lit ? "border-foreground" : "border-muted-foreground")}
      />
      <View style={{ width: core, height: core, borderRadius: core / 2 }} className={lit ? "bg-foreground" : "bg-muted-foreground"} />
      {spinning && !reduced && (
        <Animated.View style={[box, SPIN]}>
          <Moons size={size} live plain={plain} />
        </Animated.View>
      )}
      {!spinning && live && !reduced && <Turning size={size} plain={plain} />}
      {(!(live || spinning) || reduced) && (
        <View style={box}>
          <Moons size={size} plain={plain} live={lit} />
        </View>
      )}
    </View>
  );
};
