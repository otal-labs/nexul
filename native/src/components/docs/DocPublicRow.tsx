import Globe from "lucide-react-native/icons/globe";
import { Linking, Pressable, View } from "react-native";

import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import type { Doc } from "@/models/Doc";
import { publicDocPath } from "@/models/DocFolder";
import { useSessionStore } from "@/stores/sessionStore";

// Says that anyone can read the doc, since its folder is published, with the address that opens its public page.
export const DocPublicRow = ({ doc }: { doc: Doc }) => {
  const { data: folders } = useFetchDocFolders(doc.project_id);
  const host = useSessionStore((s) => s.host);
  const site = folders?.find((f) => f.id === doc.folder_id)?.public;
  if (!site) return null;
  const address = instanceAddress(publicDocPath(site, doc.id), host);
  return (
    <Pressable role="link" aria-label={`Public: ${address}`} onPress={() => void Linking.openURL(address)} className="mx-3 mb-3 min-h-11 flex-row items-center gap-2 rounded-xl border border-border px-3 py-2 active:bg-accent">
      <Icon as={Globe} size={14} className="text-foreground" />
      <View className="min-w-0 flex-1">
        <Text className="text-row font-medium">Public</Text>
        <Text numberOfLines={2} className="font-mono text-xs text-muted-foreground">
          {address}
        </Text>
      </View>
    </Pressable>
  );
};
