import Animated, { useAnimatedStyle } from "react-native-reanimated";

import { Orbit } from "@/components/Orbit";
import { useEntrance } from "@/lib/motion";

interface LoadingDisplayProps {
  message?: string;
}

// Held back so a fast load never flashes a loader.
export const LOADER_DELAY_MS = 300;

// The wait for something with no shape to hold its place; a list or a record waits as a Skeleton.
export const LoadingDisplay = ({ message = "Loading" }: LoadingDisplayProps) => {
  const shown = useEntrance(150, LOADER_DELAY_MS);
  const fade = useAnimatedStyle(() => ({ opacity: shown.get() }));
  return (
    <Animated.View accessible role="progressbar" aria-label={message} style={fade} className="flex-1 items-center justify-center px-6 py-10">
      <Orbit size={28} spinning />
    </Animated.View>
  );
};
