import { useRouter } from "expo-router";
import ListOrdered from "lucide-react-native/icons/list-ordered";
import Share2 from "lucide-react-native/icons/share-2";
import type { ReactNode } from "react";
import { Pressable, Share, View } from "react-native";
import { useCSSVariable } from "uniwind";

import { Text } from "@/components/ui/text";
import { useSessionStore } from "@/stores/sessionStore";

// A trace zip opens as its steps, read as text by the server; the zip itself only leaves through the share sheet, as a link.
export const MessageTrace = ({ src, name, children }: { src: string; name: string; children: ReactNode }) => {
  const router = useRouter();
  const [muted] = useCSSVariable(["--color-muted-foreground"]);
  const id = src.slice(src.lastIndexOf("/") + 1);
  const share = () => void Share.share({ message: `${useSessionStore.getState().host ?? ""}${src}`, title: name });
  return (
    <View>
      {children}
      <View className="flex-row gap-1">
        <Pressable
          role="button"
          aria-label={`Steps of ${name}`}
          onPress={() => router.push({ pathname: "/chat/trace/[id]", params: { id, name } })}
          className="min-h-11 flex-row items-center gap-1 rounded-md px-1.5 active:bg-accent"
        >
          <ListOrdered color={String(muted)} size={14} />
          <Text className="text-xs text-muted-foreground">Steps</Text>
        </Pressable>
        <Pressable role="button" aria-label={`Share a link to ${name}`} onPress={share} className="min-h-11 flex-row items-center gap-1 rounded-md px-1.5 active:bg-accent">
          <Share2 color={String(muted)} size={14} />
          <Text className="text-xs text-muted-foreground">Share link</Text>
        </Pressable>
      </View>
    </View>
  );
};
