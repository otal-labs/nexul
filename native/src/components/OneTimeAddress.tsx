import { View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
import { Text } from "@/components/ui/text";

// An address the server keeps only as a hash, so this answer is the one time it can be copied.
export const OneTimeAddress = ({ address, what }: { address: string; what: string }) => (
  <View className="gap-2.5 rounded-xl bg-muted px-4 py-3">
    <Text className="text-row font-medium">Copy this link now. It won&apos;t be shown again.</Text>
    <Text selectable className="font-mono text-xs">
      {address}
    </Text>
    <View className="self-start">
      <CopyButton value={address} what={what} />
    </View>
  </View>
);
