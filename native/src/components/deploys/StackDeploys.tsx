import { useRouter } from "expo-router";
import { useCallback } from "react";

import { latestDeploy } from "@nexul/client-core/deployLog";
import { DeployStrategy } from "@nexul/client-core/deployStates";

import { DeployRow } from "@/components/deploys/DeployRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { deployQuery, useDeployStarter } from "@/hooks/DeployHooks";
import { useFetchStackDeployHistory } from "@/hooks/StackHooks";
import { useReadAhead } from "@/lib/readAhead";
import type { Deploy, Stack } from "@/models/Stack";

const SHOWN = 5;

export const useOpenDeploy = () => {
  const router = useRouter();
  const readAhead = useReadAhead();
  return useCallback(
    (deploy: Deploy) => {
      readAhead(deployQuery.options(deploy.id));
      router.push(`/deploys/deploy/${deploy.id}`);
    },
    [readAhead, router],
  );
};

// Why the phone offers no Redeploy, where it can't.
const redeployNote = (stack: Stack, deploys: Deploy[] | undefined) => {
  if (stack.strategy === DeployStrategy.Compose) return "Redeploy from the web: this stack builds from its compose file.";
  if (stack.strategy === DeployStrategy.Run && deploys && !latestDeploy(deploys)?.image) return "Nothing to redeploy yet: this stack has no deployed image.";
  return undefined;
};

// The newest deploys, and the way to all of them.
export const StackDeploys = ({ stack }: { stack: Stack }) => {
  const router = useRouter();
  const { data, error, isPending } = useFetchStackDeployHistory(stack.id);
  const starterOf = useDeployStarter();
  const open = useOpenDeploy();
  const deploys = data?.pages[0]?.items;
  const total = data?.pages.at(-1)?.total ?? 0;
  const note = redeployNote(stack, deploys);
  return (
    <Well title="Deploys">
      {isPending && <Skeleton message="Loading deploys" rows={3} sub className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {deploys && deploys.length === 0 && <Text className="px-4 pb-3 pt-1 text-label text-muted-foreground">No deploys yet.</Text>}
      {deploys?.slice(0, SHOWN).map((d) => <DeployRow key={d.id} inset deploy={d} starter={starterOf(d)} onOpen={open} />)}
      {total > SHOWN && (
        <Row
          inset
          quiet
          chevron
          title="All deploys"
          trailing={total.toLocaleString()}
          onPress={() => router.push({ pathname: "/deploys/stack/[id]/deploys", params: { id: stack.id } })}
        />
      )}
      {note && <Text className="px-4 pb-3 pt-1 text-row text-muted-foreground">{note}</Text>}
    </Well>
  );
};
