import * as Haptics from "expo-haptics";

// Feedback is a nicety: a phone without a motor rejects, and that never reaches a press.
const fire = (run: () => Promise<void>) => void run().catch(() => undefined);

// A picker's new choice, a switch or checkbox flipped, a change completed, a destructive step confirmed.
export const haptics = {
  selection: () => fire(Haptics.selectionAsync),
  toggle: () => fire(() => Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Light)),
  success: () => fire(() => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Success)),
  warning: () => fire(() => Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning)),
};
