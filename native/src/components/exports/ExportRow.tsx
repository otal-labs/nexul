import { exportContents, exportStateLabel, exportTone, type Export, type ExportTone } from "@nexul/client-core/exports";
import { formatBytes } from "@nexul/client-core/fileSize";
import ExternalLink from "lucide-react-native/icons/external-link";
import FileArchive from "lucide-react-native/icons/file-archive";
import { Linking, View } from "react-native";

import { RelativeTime } from "@/components/RelativeTime";
import { StatusTile } from "@/components/StatusTile";
import { Button } from "@/components/ui/button";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

const dot: Record<ExportTone, string> = { info: "bg-info", success: "bg-success", destructive: "bg-destructive", muted: "bg-muted-foreground" };

interface ExportRowProps {
  item: Export;
  project: string;
  // The web's Export page, where the zip downloads: the phone has nowhere to save it.
  webPage: string | null;
  first: boolean;
}

// The web row's facts; its creator's download opens the web page while the zip lasts.
export const ExportRow = ({ item, project, webPage, first }: ExportRowProps) => {
  const held = `${exportContents(item.counts)} · ${formatBytes(item.size)}`;
  const detail = {
    queued: "Writing the zip",
    completed: item.expires_at ? `${held} · until ${formatSendTime(item.expires_at)}` : held,
    failed: item.error,
    expired: held,
  }[item.state];
  return (
    <View className={cn("flex-row gap-3 px-4 py-3", !first && "border-t border-border")}>
      <StatusTile icon={FileArchive} dot={dot[exportTone[item.state]]} />
      <View className="min-w-0 flex-1 gap-0.5">
        <View className="flex-row flex-wrap items-baseline justify-between gap-x-3">
          <Text className="shrink text-body font-medium">{project}</Text>
          <Text className="font-mono text-xs text-muted-foreground">
            <RelativeTime iso={item.created_at} />
          </Text>
        </View>
        <Text className={cn("text-row", item.state === "failed" ? "text-destructive" : "text-muted-foreground")}>
          {detail ? `${exportStateLabel[item.state]} · ${detail}` : exportStateLabel[item.state]}
        </Text>
        {item.download_url && webPage && (
          <View className="flex-row pt-2">
            <Button variant="outline" size="sm" onPress={() => void Linking.openURL(webPage)}>
              <Icon as={ExternalLink} size={14} className="text-foreground" />
              <Text>Download on the web</Text>
            </Button>
          </View>
        )}
      </View>
    </View>
  );
};
