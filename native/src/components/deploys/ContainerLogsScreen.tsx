import { useLocalSearchParams } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { LogLine } from "@/components/deploys/LogLine";
import { LogList } from "@/components/deploys/LogList";
import { Dot } from "@/components/Dot";
import { EmptyState } from "@/components/EmptyState";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Screen, ScreenFill, useScreenSpace } from "@/components/screen/Screen";
import { ScrollText, WifiOff } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { useContainerLogs, type LogStatus } from "@/hooks/ContainerLogHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import type { ContainerLogEntry } from "@/models/Stack";

const describe = (status: LogStatus, following: boolean): { label: string; dot: string } => {
  if (status === "offline") return { label: "Runner offline, reconnecting…", dot: "bg-warning-mark" };
  if (status === "ended") return { label: "Stream ended", dot: "bg-muted-foreground" };
  if (status === "connecting") return { label: "Connecting…", dot: "bg-muted-foreground" };
  if (!following) return { label: "Paused", dot: "bg-muted-foreground" };
  return { label: "Live", dot: "bg-success" };
};

const keyOf = (entry: ContainerLogEntry) => String(entry.id);
const renderLine = ({ item }: { item: ContainerLogEntry }) => <LogLine ts={Date.parse(item.ts)} text={item.line} error={item.stream === "stderr"} />;

const Lines = ({ lines, following, onFollowing }: { lines: ContainerLogEntry[]; following: boolean; onFollowing: (following: boolean) => void }) => {
  const { top } = useScreenSpace();
  return <LogList lines={lines} keyOf={keyOf} renderLine={renderLine} following={following} onFollowing={onFollowing} top={top} />;
};

export const ContainerLogsScreen = () => {
  const { id, service } = useLocalSearchParams<{ id: string; service: string }>();
  const allowed = useAreaAccess()?.("stackLogs");
  const { lines, status, reason } = useContainerLogs(id, service, allowed === true);
  const [following, setFollowing] = useState(true);
  const refused = allowed === false || status === "forbidden";
  const output = allowed === true && !refused && lines.length > 0;
  const silent = allowed === true && !refused && lines.length === 0;
  const { label, dot } = describe(status, following);

  return (
    <Screen
      title={service}
      center={
        <View className="items-center">
          <Text role="heading" numberOfLines={1} className="text-label font-semibold">
            {service}
          </Text>
          {output && (
            <View className="flex-row items-center gap-1.5">
              <Dot className={dot} />
              <Text numberOfLines={1} className="shrink text-micro text-muted-foreground">
                {label}
              </Text>
            </View>
          )}
        </View>
      }
    >
      {!output && (
        <ScreenFill>
          {allowed === undefined && <LoadingDisplay />}
          {refused && <EmptyState icon={ScrollText} title="No access to these logs" message="Reading a stack's logs needs the stack logs permission." />}
          {silent && status === "connecting" && <LoadingDisplay message="Connecting" />}
          {silent && status === "offline" && <EmptyState icon={WifiOff} title="Runner offline" message={reason || "The logs resume once its runner reconnects."} />}
          {silent && (status === "live" || status === "ended") && (
            <EmptyState icon={ScrollText} title="No output yet" message="Lines the service prints show up here as they arrive." />
          )}
        </ScreenFill>
      )}
      {output && <Lines lines={lines} following={following} onFollowing={setFollowing} />}
    </Screen>
  );
};
