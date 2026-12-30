import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { ScrollView, View } from "react-native";

import { latestDeploy } from "@nexul/client-core/deployLog";
import { DEPLOY_PAGE_SIZE } from "@nexul/client-core/deployPages";
import { failingCheckNames } from "@nexul/client-core/stackChecks";
import { shownServices } from "@nexul/client-core/stackServices";
import { DeployStatus, DeployStrategy } from "@nexul/client-core/deployStates";

import { ActionButton } from "@/components/action/ActionButton";
import { ContainerRow } from "@/components/deploys/ContainerRow";
import { DeployRow } from "@/components/deploys/DeployRow";
import { StackErrors } from "@/components/deploys/StackErrors";
import { StackSecretsChangedNotice } from "@/components/deploys/StackSecretsChangedNotice";
import { StackLiveWell } from "@/components/deploys/StackLiveWell";
import { StackOwnership } from "@/components/deploys/StackOwnership";
import { StackResources } from "@/components/deploys/StackResources";
import { StackRunbooks } from "@/components/deploys/StackRunbooks";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SectionHead } from "@/components/SectionHead";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchStack, useFetchStackChecks, useFetchStackDeployHistory, useFetchStackServices, useStackActions } from "@/hooks/StackHooks";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import type { Container } from "@/models/Stack";

export const StackScreen = () => {
  const router = useRouter();
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: stack, error, isPending } = useFetchStack(id);
  const answer = useStackActions(stack);
  const history = useFetchStackDeployHistory(id);
  const deploys = history.data?.pages.flatMap((p) => p.items);
  const older = (history.data?.pages.at(-1)?.total ?? 0) - (deploys?.length ?? 0);
  const { data: listed, error: containersError, isPending: containersPending } = useFetchStackServices(id);
  const containers: Container[] | undefined = listed && shownServices(listed, stack);
  // A failed read leaves Health unsaid rather than claiming every check passes, the same as no checks at all.
  const { data: checks } = useFetchStackChecks(id);
  const canReadLogs = useAreaAccess(stack?.project_id || undefined)?.("stackLogs") === true;

  const logsOpener = (stackId: string, service: string) => {
    if (!canReadLogs || !listed?.some((c) => c.name === service)) return undefined;
    return () => router.push({ pathname: "/deploys/stack/[id]/logs/[service]", params: { id: stackId, service } });
  };

  const outageOf = (service: string) => stack?.outages?.find((o) => o.service === service);
  const degradedOf = (service: string) => stack?.degraded?.find((d) => d.service === service);
  const openEpisode = (stackId: string, episodeId: string | undefined) =>
    episodeId && router.push({ pathname: "/deploys/stack/[id]/episodes/[episodeId]", params: { id: stackId, episodeId } });

  const latest = latestDeploy(deploys);
  const isRun = stack?.strategy === DeployStrategy.Run;
  const canRedeploy = isRun && !!latest?.image;
  // The server refuses a second deploy while one is active; live deploy.updated events re-enable the button.
  const deploying = latest?.status === DeployStatus.Pending || latest?.status === DeployStatus.Running;

  const changed = stack?.secrets_changed ?? [];
  // The notice carries this button when it shows, so the screen never has two.
  const redeploy = canRedeploy && latest && stack && (
    <ActionButton
      permission="deploys:write"
      projectId={stack.project_id || undefined}
      answer={answer("deploys:write")}
      verb="deploy"
      name="Redeploy"
      disabled={deploying}
      onPress={() => router.push({ pathname: "/deploys/redeploy", params: { stackId: stack.id, image: latest.image } })}
    >
      <Text>{deploying ? "Deploy in progress" : "Redeploy"}</Text>
    </ActionButton>
  );

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Stack" }} />
      {isPending && <LoadingDisplay message="Loading the stack" />}
      {error && <ErrorDisplay error={error} notFound="This stack doesn't exist or was deleted." />}
      {stack && <ScreenHeader eyebrow={stack.machine} title={stack.name} meta={`${stack.strategy} stack`} className="pt-2" />}
      {stack && (
        <View className="gap-6 px-4">
          <StackLiveWell latest={latest} containers={containers} failing={failingCheckNames(checks?.checks)} />

          {changed.length > 0 && <StackSecretsChangedNotice names={changed}>{redeploy}</StackSecretsChangedNotice>}
          {changed.length === 0 && redeploy}
          {stack.strategy === DeployStrategy.Compose && (
            <Text className="text-row text-muted-foreground">Redeploy from the web: this stack builds from its compose file.</Text>
          )}
          {isRun && !canRedeploy && <Text className="text-row text-muted-foreground">Nothing to redeploy yet: this stack has no deployed image.</Text>}

          {stack.runbooks && stack.runbooks.length > 0 && <StackRunbooks runbooks={stack.runbooks} />}

          <View className="gap-2">
            <SectionHead className="px-1">Services</SectionHead>
            {containersPending && <LoadingDisplay message="Loading services" />}
            {containersError && <ErrorDisplay error={containersError} className="px-0" />}
            {containers && containers.length === 0 && <EmptyRow message="No services parsed yet." />}
            {containers && containers.length > 0 && (
              <View className="overflow-hidden rounded-xl border border-border bg-card">
                {containers.map((c, i) => (
                  <ContainerRow
                    key={c.id}
                    container={c}
                    first={i === 0}
                    onOpenLogs={logsOpener(stack.id, c.name)}
                    outage={outageOf(c.name)}
                    degraded={degradedOf(c.name)}
                    onOpenEpisode={() => openEpisode(stack.id, (outageOf(c.name) ?? degradedOf(c.name))?.id)}
                  />
                ))}
              </View>
            )}
          </View>

          {canReadLogs && <StackErrors stackId={stack.id} projectId={stack.project_id || undefined} answer={answer("stacks:write")} />}

          {stack.project_id && <StackOwnership stackId={stack.derived_from || stack.id} />}

          <StackResources stackId={stack.id} />

          <View className="gap-2">
            <SectionHead className="px-1">Deploy history</SectionHead>
            {history.isPending && <LoadingDisplay message="Loading deploys" />}
            {history.error && <ErrorDisplay error={history.error} className="px-0" />}
            {deploys && deploys.length === 0 && <EmptyRow message="No deploys yet." />}
            {deploys && deploys.length > 0 && (
              <View className="overflow-hidden rounded-xl border border-border bg-card">
                {deploys.map((d, i) => (
                  <DeployRow key={d.id} deploy={d} first={i === 0} onPress={() => router.push(`/deploys/deploy/${d.id}`)} />
                ))}
              </View>
            )}
            {history.hasNextPage && (
              <Button variant="outline" disabled={history.isFetchingNextPage} onPress={() => void history.fetchNextPage()}>
                <Text>{`Show ${Math.min(older, DEPLOY_PAGE_SIZE)} older`}</Text>
              </Button>
            )}
          </View>
        </View>
      )}
    </ScrollView>
  );
};
