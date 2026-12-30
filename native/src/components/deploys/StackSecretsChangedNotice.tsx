import { View } from "react-native";

import { Dot } from "@/components/Dot";
import { Text } from "@/components/ui/text";

// Says which referenced secrets changed value since the last deploy; the next deploy clears it.
export const StackSecretsChangedNotice = ({ names }: { names: string[] }) => (
  <View className="flex-row items-start gap-3 rounded-xl bg-card px-4 py-3">
    <Dot className="mt-[7px] bg-warning-mark" />
    <Text className="flex-1 text-body font-medium">{`${names.join(", ")} changed since the last deploy`}</Text>
  </View>
);
