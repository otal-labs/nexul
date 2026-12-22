import { useRouter } from "expo-router";
import { View } from "react-native";

import { DeployStatus } from "@nexul/client-core/deployStates";

import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useInvestigatePlay } from "@/hooks/PlayHooks";
import { useFetchStack } from "@/hooks/StackHooks";
import type { Deploy } from "@/models/Stack";

// Offered on a failed deploy to whoever may run Investigate a crash on its stack; the run sheet hands the run this deploy.
export const DiagnoseDeployRow = ({ deploy }: { deploy: Deploy }) => {
  const router = useRouter();
  const { data: stack } = useFetchStack(deploy.stack_id);
  const projectId = stack?.project_id ?? "";
  const failed = deploy.status === DeployStatus.Failed;
  const play = useInvestigatePlay(projectId, failed);
  if (!failed || !stack || !play) return null;
  const params = { playId: play.id, label: play.label, targetType: "stack", targetId: stack.id, projectId, stage: "", deployId: deploy.id };
  return (
    <View className="px-4 pb-3">
      <Button variant="outline" onPress={() => router.push({ pathname: "/deploys/run-play", params })}>
        <Text>Diagnose</Text>
      </Button>
    </View>
  );
};
