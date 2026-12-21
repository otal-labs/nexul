import * as Haptics from "expo-haptics";
import { Platform } from "react-native";

// Feedback is a nicety: the web would buzz the Vibration API and a phone without a motor rejects, so neither reaches a press.
const fire = (run: () => Promise<void>) => {
  if (Platform.OS === "web") return;
  run().catch(() => undefined);
};

// A picker's new choice, a switch or checkbox flipped, a change completed, a destructive step confirmed.
export const haptics = {
  selection: () => fire(Haptics.selectionAsync),
  toggle: () => fire(() => Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light)),
  success: () => fire(() => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success)),
  warning: () => fire(() => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning)),
};
