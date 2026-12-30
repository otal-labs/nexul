import type { ReactNode } from "react";
import { View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";


interface FieldScreenProps {
  children: ReactNode;
}

// A tab's root and the connect screens: the ground, content below the status bar, no app bar.
export const FieldScreen = ({ children }: FieldScreenProps) => {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1 bg-background">
      <View style={{ flex: 1, paddingTop: insets.top }}>
        {children}
      </View>
    </View>
  );
};
