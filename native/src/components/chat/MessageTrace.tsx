import { useRouter } from "expo-router";
import type { ReactNode } from "react";
import { Share, View } from "react-native";

import { Chip } from "@/components/Chip";
import { ListOrdered, Share2 } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { useSessionStore } from "@/stores/sessionStore";

// A trace zip opens as its steps, read as text by the server; the zip itself only leaves through the share sheet, as a link.
export const MessageTrace = ({ src, name, children }: { src: string; name: string; children: ReactNode }) => {
  const router = useRouter();
  const id = src.slice(src.lastIndexOf("/") + 1);
  const share = () => void Share.share({ message: `${useSessionStore.getState().host ?? ""}${src}`, title: name });
  return (
    <View>
      {children}
      <View className="flex-row flex-wrap gap-2 py-1.5">
        <Chip
          aria-label={`Steps of ${name}`}
          leading={<Icon as={ListOrdered} className="size-4 text-muted-foreground" />}
          label="Steps"
          onPress={() => router.push({ pathname: "/chat/trace/[id]", params: { id, name } })}
        />
        <Chip aria-label={`Share a link to ${name}`} leading={<Icon as={Share2} className="size-4 text-muted-foreground" />} label="Share link" onPress={share} />
      </View>
    </View>
  );
};
