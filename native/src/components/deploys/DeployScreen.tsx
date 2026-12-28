import { LegendList } from "@legendapp/list/react-native";
import { Stack, useLocalSearchParams } from "expo-router";
import { View } from "react-native";

import { DeployStatus } from "@nexul/client-core/deployStates";

import { CancelDeployRow } from "@/components/deploys/CancelDeployRow";
import { DiagnoseDeployRow } from "@/components/deploys/DiagnoseDeployRow";
import { DeployLogLineRow } from "@/components/deploys/DeployLogLineRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RelativeTime } from "@/components/RelativeTime";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Text } from "@/components/ui/text";
import { useFetchDeploy, useFetchDeployLog } from "@/hooks/DeployHooks";
import { cn } from "@/lib/utils";
import { deployStatusDot, deployTitle, type Deploy } from "@/models/Stack";

// The header names the outcome, the way the web's deploy page does.
const OUTCOME: Record<DeployStatus, string> = {
  [DeployStatus.Pending]: "Waiting for a runner",
  [DeployStatus.Running]: "Deploying",
  [DeployStatus.Healthy]: "Deployed",
  [DeployStatus.Failed]: "Deploy failed",
};

// A deploy stays pending until it ends, and its log starts once a runner is there for it.
const outcome = (deploy: Deploy, started: boolean) => (deploy.status === DeployStatus.Pending && started ? OUTCOME[DeployStatus.Running] : (OUTCOME[deploy.status] ?? deploy.status));

const ended = (deploy: Deploy) => deploy.status === DeployStatus.Healthy || deploy.status === DeployStatus.Failed;

const DeployMeta = ({ deploy }: { deploy: Deploy }) => (
  <>
    <View className={cn("size-2 rounded-full", deployStatusDot(deploy.status))} />
    <Text className="font-mono text-xs text-muted-foreground">{deployTitle(deploy)}</Text>
    <Text className="font-mono text-xs text-muted-foreground">
      <RelativeTime iso={deploy.created_at} />
    </Text>
  </>
);

export const DeployScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: deploy, error: deployError, isPending: deployPending } = useFetchDeploy(id);
  const { data: lines, error: logError, isPending: logPending } = useFetchDeployLog(id);

  return (
    <View className="flex-1 bg-background">
      <Stack.Screen options={{ title: "Deploy" }} />
      {deployPending && <LoadingDisplay message="Loading the deploy" />}
      {deployError && <ErrorDisplay error={deployError} notFound="This deploy doesn't exist or was deleted." />}
      {deploy && <ScreenHeader title={outcome(deploy, !!lines?.length)} meta={<DeployMeta deploy={deploy} />} className="pt-2" />}
      {deploy && <CancelDeployRow deploy={deploy} />}
      {deploy && <DiagnoseDeployRow deploy={deploy} />}
      {logPending && <LoadingDisplay message="Loading the log" />}
      {logError && <ErrorDisplay error={logError} />}
      {deploy && lines && lines.length === 0 && (
        <View className="mx-4 mb-4 flex-1 items-center justify-center rounded-xl border border-border bg-surface-2 px-6">
          <Text className="text-center text-row text-muted-foreground">{ended(deploy) ? "No output recorded" : "Waiting for the runner to pick this up"}</Text>
        </View>
      )}
      {lines && lines.length > 0 && (
        <View className="mx-3 mb-3 flex-1 overflow-hidden rounded-xl border border-border bg-surface-2">
          <LegendList
            data={lines}
            keyExtractor={(line) => String(line.seq)}
            renderItem={({ item }) => <DeployLogLineRow line={item} />}
            estimatedItemSize={20}
            recycleItems
            initialScrollAtEnd
            alignItemsAtEnd
            maintainScrollAtEnd
            contentContainerStyle={{ paddingVertical: 8 }}
          />
        </View>
      )}
    </View>
  );
};
