import type { ReactNode } from "react";
import { KeyboardAvoidingView } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

// Around a Screen that is typed in: edge-to-edge Android never resizes the window, so the whole screen, its footer with it, ends
// where the keyboard starts. The footer's own bottom inset is taken back, since the keyboard already covers the gesture bar.
export const KeyboardRoom = ({ children }: { children: ReactNode }) => {
  const { bottom } = useSafeAreaInsets();
  return (
    <KeyboardAvoidingView behavior="padding" keyboardVerticalOffset={-bottom} className="flex-1 bg-background">
      {children}
    </KeyboardAvoidingView>
  );
};
