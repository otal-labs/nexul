import { useLocalSearchParams, useRouter } from "expo-router";

import { ConfirmSheet } from "@/components/ConfirmSheet";
import { Text } from "@/components/ui/text";
import { useDeployStack, useFetchStack, useStackActions } from "@/hooks/StackHooks";

type RedeployParams = { stackId: string; image: string };

export const RedeployScreen = () => {
  const router = useRouter();
  const { stackId, image } = useLocalSearchParams<RedeployParams>();
  const { data: stack } = useFetchStack(stackId);
  const answer = useStackActions(stack);
  const deploy = useDeployStack();

  return (
    <ConfirmSheet
      title={stack ? `Redeploy ${stack.name}` : "Redeploy"}
      message="Pulls the image again and restarts the container."
      mutation={deploy}
      permission="deploys:write"
      projectId={stack?.project_id || undefined}
      answer={answer("deploys:write")}
      verb="deploy"
      name="Redeploy"
      busyLabel="Redeploying…"
      onPress={() => deploy.mutate({ stackId, image }, { onSuccess: () => router.back() })}
    >
      <Text className="rounded-lg bg-popover-card px-4 py-3 font-mono text-row" numberOfLines={1}>
        {image}
      </Text>
    </ConfirmSheet>
  );
};
