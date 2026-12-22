import { useLocalSearchParams, useRouter } from "expo-router";

import { ConfirmSheet } from "@/components/ConfirmSheet";
import { useCancelDeploy, useFetchDeploy } from "@/hooks/DeployHooks";
import { useFetchStack, useStackActions } from "@/hooks/StackHooks";

export const CancelDeploySheet = () => {
  const router = useRouter();
  const { deployId } = useLocalSearchParams<{ deployId: string }>();
  const { data: deploy } = useFetchDeploy(deployId);
  const { data: stack } = useFetchStack(deploy?.stack_id);
  const answer = useStackActions(stack);
  const cancel = useCancelDeploy();

  return (
    <ConfirmSheet
      title={stack ? `Cancel the deploy of ${stack.name}?` : "Cancel this deploy?"}
      message="The runner stops this deploy where it is. Start a new deploy from the stack when you want to try again."
      mutation={cancel}
      permission="deploys:write"
      projectId={stack?.project_id || undefined}
      answer={answer("deploys:write")}
      verb="cancel deploys"
      name="Cancel deploy"
      busyLabel="Cancelling…"
      cancelLabel="Keep deploying"
      variant="destructive"
      onPress={() => cancel.mutate(deployId, { onSuccess: () => router.back() })}
    />
  );
};
