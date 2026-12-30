import { Linking, View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
import { Button } from "@/components/ui/button";
import { ExternalLink } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { instanceAddress } from "@/lib/instanceAddress";
import { useSessionStore } from "@/stores/sessionStore";

// A public page's address strangers open, whole and selectable, with the two things a phone does with a link.
export const AddressRow = ({ url: sent, hint }: { url: string; hint?: string }) => {
  const url = instanceAddress(sent, useSessionStore((s) => s.host));
  return (
    <View className="gap-1.5 px-4 pb-3 pt-1">
      <Text className="text-label text-muted-foreground">Address</Text>
      <Text selectable className="font-mono text-row">
        {url}
      </Text>
      {hint && <Text className="text-row text-muted-foreground">{hint}</Text>}
      <View className="flex-row flex-wrap gap-2 pt-1.5">
        <Button variant="outline" size="sm" onPress={() => void Linking.openURL(url)}>
          <Icon as={ExternalLink} size={14} className="text-foreground" />
          <Text>Open</Text>
        </Button>
        <CopyButton value={url} what="address" />
      </View>
    </View>
  );
};
