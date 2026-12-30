import { Linking, View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
import { Button } from "@/components/ui/button";
import { ExternalLink, Globe } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchDocFolders } from "@/hooks/DocFolderHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import type { Doc } from "@/models/Doc";
import { publicDocPath } from "@/models/DocFolder";
import { useSessionStore } from "@/stores/sessionStore";

// Whether anyone can read the doc, because its folder is published, and the address they read it at.
export const usePublicDoc = (doc: Doc): { published: boolean; address: string | undefined } => {
  const { data: folders } = useFetchDocFolders(doc.project_id);
  const host = useSessionStore((s) => s.host);
  // The public site skips archived docs, so the mark would point at a missing page.
  const site = !doc.archived && folders?.find((f) => f.id === doc.folder_id)?.public;
  if (!site) return { published: false, address: undefined };
  // A folder kept from an earlier launch has no address until the server answers.
  return { published: true, address: site.site ? instanceAddress(publicDocPath(site, doc.id), host) : undefined };
};

// Says that anyone can read the doc, with the address of its public page to open or copy.
export const DocPublicRow = ({ doc }: { doc: Doc }) => {
  const { published, address } = usePublicDoc(doc);
  if (!published) return null;
  return (
    <View className="gap-2.5 rounded-xl bg-popover-card px-4 py-3">
      <View className="flex-row items-center gap-3">
        <Icon as={Globe} className="size-5 text-soft-foreground" />
        <Text className="text-body font-medium">Public</Text>
      </View>
      {address && (
        <>
          <Text selectable className="font-mono text-row text-muted-foreground">
            {address}
          </Text>
          <View className="flex-row flex-wrap gap-2">
            <Button variant="outline" size="sm" onPress={() => void Linking.openURL(address)}>
              <Icon as={ExternalLink} className="size-4" />
              <Text>Open</Text>
            </Button>
            <CopyButton value={address} what="public doc" />
          </View>
        </>
      )}
    </View>
  );
};
