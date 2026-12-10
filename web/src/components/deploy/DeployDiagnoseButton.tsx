import { PlayButton } from "@/components/play/PlayButton";
import { useInvestigatePlay } from "@/hooks/PlayHooks";
import { useFetchStack } from "@/hooks/StackHooks";
import type { Deploy } from "@/models/Stack";

interface DeployDiagnoseButtonProps {
  deploy: Deploy;
}

// Runs Investigate a crash on a failed deploy, handing it this deploy's log; hidden to anyone who may not run it.
export const DeployDiagnoseButton = ({ deploy }: DeployDiagnoseButtonProps) => {
  const { data: stack } = useFetchStack(deploy.stack_id);
  const play = useInvestigatePlay(stack?.project_id ?? "");
  if (deploy.status !== "failed" || !stack || !play) return null;
  return <PlayButton play={play} projectId={stack.project_id} targetType="stack" targetId={stack.id} deployId={deploy.id} label="Diagnose" />;
};
