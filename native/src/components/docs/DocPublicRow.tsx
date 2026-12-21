import { setStringAsync } from "expo-clipboard";
import Check from "lucide-react-native/icons/check";
import Copy from "lucide-react-native/icons/copy";
import ExternalLink from "lucide-react-native/icons/external-link";
import Globe from "lucide-react-native/icons/globe";
import { useState } from "react";
import { Linking, View } from "react-native";

import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import type { Doc } from "@/models/Doc";
import { publicDocPath } from "@/models/DocFolder";
import { useSessionStore } from "@/stores/sessionStore";

// Says that anyone can read the doc, since its folder is published, with the address of its public page to open or copy.
export const DocPublicRow = ({ doc }: { doc: Doc }) => {
  const { data: folders } = useFetchDocFolders(doc.project_id);
  const host = useSessionStore((s) => s.host);
  // The public site skips archived docs, so the mark would point at a missing page.
  const site = !doc.archived && folders?.find((f) => f.id === doc.folder_id)?.public;
  if (!site) return null;
  return <PublicAddress address={instanceAddress(publicDocPath(site, doc.id), host)} />;
};

const PublicAddress = ({ address }: { address: string }) => {
  const [copied, setCopied] = useState(false);
  const copy = () =>
    setStringAsync(address).then(
      () => setCopied(true),
      (error: unknown) => console.warn("public doc: copy failed", error),
    );
  return (
    <View className="mx-3 mb-3 gap-2.5 rounded-xl border border-border px-4 py-3">
      <View className="flex-row items-center gap-2">
        <Icon as={Globe} size={14} className="text-foreground" />
        <Text className="text-row font-medium">Public</Text>
      </View>
      <Text selectable className="font-mono text-xs text-muted-foreground">
        {address}
      </Text>
      <View className="flex-row flex-wrap gap-2">
        <Button variant="outline" size="sm" onPress={() => void Linking.openURL(address)}>
          <Icon as={ExternalLink} size={14} className="text-foreground" />
          <Text>Open</Text>
        </Button>
        <Button variant="outline" size="sm" onPress={copy}>
          <Icon as={copied ? Check : Copy} size={14} className={copied ? "text-success" : "text-foreground"} />
          <Text>{copied ? "Copied" : "Copy"}</Text>
        </Button>
      </View>
    </View>
  );
};
