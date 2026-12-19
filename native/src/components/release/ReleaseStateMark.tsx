import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleDashed from "lucide-react-native/icons/circle-dashed";
import { View } from "react-native";

import { releaseStateLabel, type ReleaseState } from "@nexul/client-core/releases";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";

// Planned or Shipped, as an icon in its status hue beside plain text, the web's mark.
export const ReleaseStateMark = ({ state }: { state: ReleaseState }) => (
  <View className="flex-row items-center gap-1.5">
    <Icon as={state === "shipped" ? CircleCheck : CircleDashed} size={14} className={state === "shipped" ? "text-success" : "text-muted-foreground"} />
    <Text className="text-row text-muted-foreground">{releaseStateLabel(state)}</Text>
  </View>
);
