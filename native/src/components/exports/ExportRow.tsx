import { exportContents, exportStateLabel, exportTone, type Export } from "@nexul/client-core/exports";
import { formatBytes } from "@nexul/client-core/fileSize";
import { memo } from "react";
import { Linking, View } from "react-native";

import { Disc } from "@/components/Disc";
import { Button } from "@/components/ui/button";
import { ExternalLink, FileArchive } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { When } from "@/components/When";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

interface ExportRowProps {
  item: Export;
  project: string;
  // The web's Export page, where the zip downloads: the phone has nowhere to save it.
  webPage: string | null;
}

// The web row's facts; its creator's download opens the web page while the zip lasts.
const ExportRowView = ({ item, project, webPage }: ExportRowProps) => {
  const held = `${exportContents(item.counts)} · ${formatBytes(item.size)}`;
  const detail = {
    queued: "Writing the zip",
    completed: item.expires_at ? `${held} · until ${formatSendTime(item.expires_at)}` : held,
    failed: item.error,
    expired: held,
  }[item.state];
  return (
    <View className="flex-row gap-3 px-5 py-2.5">
      <Disc icon={FileArchive} tone={exportTone[item.state]} />
      <View className="min-w-0 flex-1">
        <View className="flex-row items-baseline gap-3">
          <Text numberOfLines={1} className={cn("min-w-0 flex-1 text-body font-medium pr-0.5 tracking-[-0.2px]", item.state === "expired" && "text-muted-foreground")}>
            {project}
          </Text>
          <When iso={item.created_at} />
        </View>
        <Text className={cn("text-row", item.state === "failed" ? "text-destructive" : "text-muted-foreground")}>
          {detail ? `${exportStateLabel[item.state]} · ${detail}` : exportStateLabel[item.state]}
        </Text>
        {item.download_url && webPage && (
          <Button variant="outline" size="sm" className="mt-2 self-start" onPress={() => void Linking.openURL(webPage)}>
            <Icon as={ExternalLink} className="size-4" />
            <Text>Download on the web</Text>
          </Button>
        )}
      </View>
    </View>
  );
};

export const ExportRow = memo(ExportRowView);
