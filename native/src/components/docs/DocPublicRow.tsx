import ExternalLink from "lucide-react-native/icons/external-link";
import Globe from "lucide-react-native/icons/globe";
import { Linking, View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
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
  // A folder kept from an earlier launch has no address until the server answers.
  return <PublicMark address={site.site ? instanceAddress(publicDocPath(site, doc.id), host) : undefined} />;
};

const PublicMark = ({ address }: { address: string | undefined }) => (
  <View className="mx-3 mb-3 gap-2.5 rounded-xl border border-border px-4 py-3">
    <View className="flex-row items-center gap-2">
      <Icon as={Globe} size={14} className="text-foreground" />
      <Text className="text-row font-medium">Public</Text>
    </View>
    {address && (
      <>
        <Text selectable className="font-mono text-xs text-muted-foreground">
          {address}
        </Text>
        <View className="flex-row flex-wrap gap-2">
          <Button variant="outline" size="sm" onPress={() => void Linking.openURL(address)}>
            <Icon as={ExternalLink} size={14} className="text-foreground" />
            <Text>Open</Text>
          </Button>
          <CopyButton value={address} what="public doc" />
        </View>
      </>
    )}
  </View>
);
