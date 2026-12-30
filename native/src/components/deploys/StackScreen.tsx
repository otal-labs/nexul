import { useLocalSearchParams, useRouter } from "expo-router";
import { View } from "react-native";

import { latestDeploy } from "@nexul/client-core/deployLog";
import { DeployStatus, DeployStrategy } from "@nexul/client-core/deployStates";
import { failingCheckNames } from "@nexul/client-core/stackChecks";

import { isNotFound } from "@/api/errors";
import { ActionButton } from "@/components/action/ActionButton";
import { Fold } from "@/components/deploys/Fold";
import { StackChips } from "@/components/deploys/StackChips";
import { StackDeploys } from "@/components/deploys/StackDeploys";
import { StackErrors } from "@/components/deploys/StackErrors";
import { StackFigures } from "@/components/deploys/StackFigures";
import { StackOwnership } from "@/components/deploys/StackOwnership";
import { StackResources } from "@/components/deploys/StackResources";
import { StackRunbooks } from "@/components/deploys/StackRunbooks";
import { StackSecretsChangedNotice } from "@/components/deploys/StackSecretsChangedNotice";
import { StackServices } from "@/components/deploys/StackServices";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, ScreenScroll } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { CapsuleButton, FLOAT } from "@/components/ui/capsule";
import { Zap } from "@/components/ui/glyphs";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchCatalog, useFetchStack, useFetchStackChecks, useFetchStackDeployHistory, useFetchStackServices, useStackActions } from "@/hooks/StackHooks";
import { useActionState } from "@/hooks/useActionState";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";

// The two acts a stack is opened for, under the thumb; nothing where the viewer may do neither.
const useStackFooter = (stackId: string) => {
  const router = useRouter();
  const { data: stack } = useFetchStack(stackId);
  const { data: services } = useFetchStackServices(stackId);
  const { data: history } = useFetchStackDeployHistory(stackId);
  const canReadLogs = useAreaAccess(stack?.project_id || undefined)?.("stackLogs") === true;
  const latest = latestDeploy(history?.pages[0]?.items);
  const gate = { permission: "deploys:write", projectId: stack?.project_id || undefined, answer: useStackActions(stack)("deploys:write"), verb: "deploy" } as const;
  const mayDeploy = useActionState(gate).state !== "hidden";
  const canRedeploy = mayDeploy && stack?.strategy === DeployStrategy.Run && !!latest?.image;
  // The server refuses a second deploy while one is active; live deploy.updated events re-enable the button.
  const deploying = latest?.status === DeployStatus.Pending || latest?.status === DeployStatus.Running;
  const showLogs = canReadLogs && !!services?.length;
  const openLogs = () => {
    const [only, ...rest] = services ?? [];
    if (only && rest.length === 0) return router.push({ pathname: "/deploys/stack/[id]/logs/[service]", params: { id: stackId, service: only.name } });
    router.push({ pathname: "/deploys/stack-logs", params: { stackId } });
  };
  if (!stack || (!showLogs && !canRedeploy)) return undefined;
  return (
    <>
      {showLogs && (
        <Button variant="outline" size="lg" className={cn("flex-1", FLOAT)} onPress={openLogs}>
          <Text>Logs</Text>
        </Button>
      )}
      {canRedeploy && (
        <ActionButton
          {...gate}
          name="Redeploy"
          size="lg"
          className="flex-1"
          disabled={deploying}
          onPress={() => router.push({ pathname: "/deploys/redeploy", params: { stackId, image: latest.image } })}
        >
          <Text numberOfLines={1}>{deploying ? "Deploy in progress" : "Redeploy"}</Text>
        </ActionButton>
      )}
    </>
  );
};

export const StackScreen = () => {
  const router = useRouter();
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data, error, isPending } = useFetchStack(id);
  // One deleted, or taken from the viewer, while it is open goes with what was read of it.
  const stack = isNotFound(error) ? undefined : data;
  const { data: history } = useFetchStackDeployHistory(id);
  // A failed read leaves the checks unsaid rather than claiming every one passes, the same as no checks at all.
  const { data: checks } = useFetchStackChecks(id);
  const { data: projects } = useFetchProjects();
  const { data: catalog } = useFetchCatalog();
  const projectId = stack?.project_id || undefined;
  const answer = useStackActions(stack);
  const canReadLogs = useAreaAccess(projectId)?.("stackLogs") === true;
  const runsPlays = useActionState({ permission: "plays:run", projectId, verb: "run plays" }).state === "live" && !!projectId;
  const footer = useStackFooter(id);
  const project = projects?.find((p) => p.id === projectId)?.name;
  const changed = stack?.secrets_changed ?? [];
  const runbooks = stack?.runbooks ?? [];

  return (
    <Screen
      title={stack?.name ?? "Stack"}
      eyebrow={project}
      footer={stack && footer}
      actions={runsPlays && <CapsuleButton icon={Zap} label="Run a play" onPress={() => router.push({ pathname: "/deploys/stack-actions", params: { stackId: id } })} />}
    >
      {!stack && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the stack" />}
          {error && <ErrorDisplay error={error} notFound="This stack doesn't exist or was deleted." />}
        </ScreenFill>
      )}
      {stack && (
        <ScreenScroll>
          {error && <ErrorDisplay error={error} />}
          <RecordTitle eyebrow={[project, `${stack.strategy} stack`].filter(Boolean).join(" · ")} title={stack.name} className="pb-3" />
          <StackChips stack={stack} latest={latestDeploy(history?.pages[0]?.items)} failing={failingCheckNames(checks?.checks)} owner={catalog?.find((e) => e.id === id)?.owner} />
          <View className="gap-3.5 px-4 pt-3.5">
            {changed.length > 0 && <StackSecretsChangedNotice names={changed} />}
            <StackFigures stackId={stack.id} />
          </View>
          <View className="pt-3.5">
            <StackServices stack={stack} canReadLogs={canReadLogs} />
            <StackDeploys stack={stack} />
          </View>
          <View className="px-4 pt-2">
            <Well>
              {canReadLogs && (
                <Fold title="Errors">
                  <StackErrors stackId={stack.id} projectId={projectId} answer={answer("stacks:write")} />
                </Fold>
              )}
              <Fold title="Resources">
                <StackResources stackId={stack.id} />
              </Fold>
              {runbooks.length > 0 && (
                <Fold title="Runbooks" trailing={String(runbooks.length)}>
                  <StackRunbooks runbooks={runbooks} />
                </Fold>
              )}
              {stack.project_id && (
                <Fold title="Ownership">
                  <StackOwnership stackId={stack.derived_from || stack.id} />
                </Fold>
              )}
            </Well>
          </View>
        </ScreenScroll>
      )}
    </Screen>
  );
};
