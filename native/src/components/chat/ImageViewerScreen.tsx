import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { Image, useWindowDimensions, View } from "react-native";
import { Gesture, GestureDetector } from "react-native-gesture-handler";
import Animated, { useAnimatedStyle, useSharedValue, withTiming } from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { isAttachmentPath } from "@nexul/client-core/chat";

import { Orbit } from "@/components/Orbit";
import { Capsule, CapsuleButton, FLOAT } from "@/components/ui/capsule";
import { ImageOff, X } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { ease, useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";
import { clampPan, clampZoom, DOUBLE_TAP_ZOOM } from "@/lib/zoom";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

// One image of a body, whole screen, with pinch, pan and double-tap zoom: how the phone shows a drawing (it never edits one).
export const ImageViewerScreen = () => {
  const router = useRouter();
  const { src = "", alt = "" } = useLocalSearchParams<{ src?: string; alt?: string }>();
  const host = useSessionStore((s) => s.host);
  const insets = useSafeAreaInsets();
  const { width, height } = useWindowDimensions();
  const still = useReducedMotion();
  const [aspect, setAspect] = useState<number>();
  const [failed, setFailed] = useState(false);

  // A route anyone can link to: only this instance's attachments get the session's token, never another address.
  const allowed = isAttachmentPath(src);
  const shownWidth = aspect ? Math.min(width, height * aspect) : width;
  const shownHeight = aspect ? shownWidth / aspect : height;

  const scale = useSharedValue(1);
  const x = useSharedValue(0);
  const y = useSharedValue(0);
  const start = useSharedValue({ scale: 1, x: 0, y: 0 });

  const move = (nextScale: number, nextX: number, nextY: number, animate: boolean) => {
    "worklet";
    const to = (value: number) => (animate && !still ? withTiming(value, { duration: 220, easing: ease.out }) : value);
    scale.set(to(nextScale));
    x.set(to(clampPan(nextX, nextScale, shownWidth, width)));
    y.set(to(clampPan(nextY, nextScale, shownHeight, height)));
  };
  const remember = () => {
    "worklet";
    start.set({ scale: scale.get(), x: x.get(), y: y.get() });
  };

  const pinch = Gesture.Pinch()
    .withTestId("image-pinch")
    .onStart(remember)
    .onUpdate((e) => move(clampZoom(start.get().scale * e.scale), x.get(), y.get(), false));
  const pan = Gesture.Pan()
    .averageTouches(true)
    .onStart(remember)
    .onUpdate((e) => move(scale.get(), start.get().x + e.translationX, start.get().y + e.translationY, false));
  // Zooms in on the tapped point, or back out to the whole image; a tap allows no travel, so two quick drags never read as a double-tap.
  const doubleTap = Gesture.Tap()
    .numberOfTaps(2)
    .maxDistance(12)
    .onEnd((e) => {
      if (scale.get() > 1) return move(1, 0, 0, true);
      const grow = DOUBLE_TAP_ZOOM - 1;
      move(DOUBLE_TAP_ZOOM, (width / 2 - e.x) * grow, (height / 2 - e.y) * grow, true);
    });

  const zoomed = useAnimatedStyle(() => ({ transform: [{ translateX: x.get() }, { translateY: y.get() }, { scale: scale.get() }] }));
  const close = () => (router.canGoBack() ? router.back() : router.replace("/"));
  const label = alt || "Image";

  return (
    <View className="flex-1 bg-background">
      {(!allowed || failed) && (
        <View role="img" aria-label={`${label} unavailable`} className="flex-1 items-center justify-center gap-2 px-6">
          <Icon as={ImageOff} className="size-6 text-muted-foreground" />
          <Text className="text-label text-muted-foreground">Image unavailable</Text>
        </View>
      )}
      {allowed && !failed && (
        <GestureDetector gesture={Gesture.Simultaneous(pinch, pan, doubleTap)}>
          <View className="flex-1 items-center justify-center overflow-hidden">
            <Animated.View testID="image-zoom" style={zoomed}>
              <Image
                accessibilityLabel={label}
                accessibilityHint="Pinch or double-tap to zoom"
                source={[{ uri: `${host ?? ""}${src}`, headers: { Authorization: `Bearer ${readSessionToken() ?? ""}` } }]}
                resizeMode="contain"
                onError={() => setFailed(true)}
                onLoad={({ nativeEvent: { source } }) => source.height > 0 && setAspect(source.width / source.height)}
                style={{ width: shownWidth, height: shownHeight }}
              />
            </Animated.View>
            {!aspect && (
              <View accessibilityLabel="Loading image" className="absolute">
                <Orbit size={28} spinning />
              </View>
            )}
          </View>
        </GestureDetector>
      )}
      <View pointerEvents="box-none" className="absolute inset-x-0 flex-row items-center gap-2.5 px-4" style={{ top: insets.top + 6 }}>
        <Capsule>
          <CapsuleButton icon={X} label="Close" onPress={close} />
        </Capsule>
        <View className={cn("h-11 min-w-0 shrink justify-center rounded-full px-4", FLOAT)}>
          <Text numberOfLines={1} className="text-label font-medium">
            {label}
          </Text>
        </View>
      </View>
    </View>
  );
};
