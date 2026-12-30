import { useLocalSearchParams, useRouter } from "expo-router";
import { useMemo, useState } from "react";
import { View } from "react-native";

import type { DeployLogLine } from "@nexul/client-core/deployLog";
import { DeployStatus } from "@nexul/client-core/deployStates";

import { ActionButton } from "@/components/action/ActionButton";
import { Chip, ChipWell } from "@/components/Chip";
import { DeployMark } from "@/components/deploys/DeployMark";
import { deploySteps, type DeployStep } from "@/components/deploys/deploySteps";
import { LogLine } from "@/components/deploys/LogLine";
import { LogList } from "@/components/deploys/LogList";
import { Dot } from "@/components/Dot";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { TimeAgo } from "@/components/RelativeTime";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenSpace } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { FLOAT } from "@/components/ui/capsule";
import { CircleCheck, CircleX, ScrollText } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useDeployStarter, useFetchDeploy, useFetchDeployLog } from "@/hooks/DeployHooks";
import { useInvestigatePlay } from "@/hooks/PlayHooks";
import { useFetchStack, useStackActions } from "@/hooks/StackHooks";
import { useActionState } from "@/hooks/useActionState";
import { cn } from "@/lib/utils";
import { deployTitle, type Deploy } from "@/models/Stack";
import { useClockStore } from "@/stores/clockStore";

// The title names the outcome, the way the web's deploy page does.
const OUTCOME: Record<DeployStatus, string> = {
  [DeployStatus.Pending]: "Waiting for a runner",
  [DeployStatus.Running]: "Deploying",
  [DeployStatus.Healthy]: "Deployed",
  [DeployStatus.Failed]: "Deploy failed",
};

const ended = (deploy: Deploy) => deploy.status === DeployStatus.Healthy || deploy.status === DeployStatus.Failed;

const StepMark = ({ state }: { state: DeployStep["state"] }) => (
  <>
    {state === "done" && <Icon as={CircleCheck} className="size-4 text-success" />}
    {state === "failed" && <Icon as={CircleX} className="size-4 text-destructive" />}
    {state === "active" && <Dot className="mx-[3px] bg-info" />}
  </>
);

const Steps = ({ deploy, lines }: { deploy: Deploy; lines: DeployLogLine[] }) => {
  const now = useClockStore((s) => s.now);
  const steps = useMemo(() => deploySteps(deploy, lines, now), [deploy, lines, now]);
  if (steps.length === 0) return null;
  return (
    <ChipWell className="mb-3">
      {steps.map((step) => (
        <Chip key={step.phase} leading={<StepMark state={step.state} />} label={step.label}>
          <Text className="text-row tabular-nums text-muted-foreground">{step.took}</Text>
        </Chip>
      ))}
    </ChipWell>
  );
};

const Summary = ({ deploy, lines }: { deploy: Deploy; lines: DeployLogLine[] | undefined }) => {
  const { top } = useScreenSpace();
  const { data: stack } = useFetchStack(deploy.stack_id);
  const starter = useDeployStarter()(deploy);
  // A deploy stays pending until it ends, and its log starts once a runner is there for it.
  const waiting = deploy.status === DeployStatus.Pending && !lines?.length;
  const title = deploy.status === DeployStatus.Pending && !waiting ? OUTCOME[DeployStatus.Running] : (OUTCOME[deploy.status] ?? deploy.status);
  return (
    <View style={{ paddingTop: top }}>
      <RecordTitle
        eyebrow={stack?.name}
        title={title}
        leading={<DeployMark status={deploy.status} waiting={waiting} />}
        meta={
          <Text className="text-label tabular-nums text-muted-foreground">
            {`${[deployTitle(deploy), starter].filter(Boolean).join(" · ")} · `}
            <TimeAgo iso={deploy.created_at} />
          </Text>
        }
        className="pb-3"
      />
      {lines && <Steps deploy={deploy} lines={lines} />}
    </View>
  );
};

// The one act a deploy still takes: stopping it while it runs, or finding out why it failed.
const useDeployFooter = (deploy: Deploy | undefined) => {
  const router = useRouter();
  const { data: stack } = useFetchStack(deploy?.stack_id);
  const failed = deploy?.status === DeployStatus.Failed;
  const projectId = stack?.project_id || undefined;
  const play = useInvestigatePlay(projectId ?? "", failed);
  const gate = { permission: "deploys:write", projectId, answer: useStackActions(stack)("deploys:write"), verb: "cancel deploys" } as const;
  const mayCancel = useActionState(gate).state !== "hidden" && !!deploy && !ended(deploy);
  const diagnose = failed && stack && play;
  if (!deploy || (!mayCancel && !diagnose)) return undefined;
  return (
    <>
      {mayCancel && (
        <ActionButton {...gate} name="Cancel deploy" variant="outline" size="lg" className={cn("flex-1", FLOAT)} onPress={() => router.push({ pathname: "/deploys/cancel", params: { deployId: deploy.id } })}>
          <Text>Cancel deploy</Text>
        </ActionButton>
      )}
      {diagnose && (
        <Button
          size="lg"
          className="flex-1"
          onPress={() =>
            router.push({
              pathname: "/deploys/run-play",
              params: { playId: play.id, label: play.label, targetType: "stack", targetId: stack.id, projectId: stack.project_id, stage: "", deployId: deploy.id },
            })
          }
        >
          <Text>Diagnose</Text>
        </Button>
      )}
    </>
  );
};

const keyOf = (line: DeployLogLine) => String(line.seq);
const renderLine = ({ item }: { item: DeployLogLine }) => <LogLine ts={item.ts} text={item.text} />;

export const DeployScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: deploy, error, isPending } = useFetchDeploy(id);
  const { data: lines, error: logError, isPending: logPending } = useFetchDeployLog(id);
  const [following, setFollowing] = useState(true);
  const footer = useDeployFooter(deploy);

  return (
    <Screen title="Deploy" footer={footer}>
      {!deploy && (
        <ScreenFill>
          {isPending && <RecordSkeleton message="Loading the deploy" />}
          {error && <ErrorDisplay error={error} notFound="This deploy doesn't exist or was deleted." />}
        </ScreenFill>
      )}
      {deploy && (
        <>
          <Summary deploy={deploy} lines={lines} />
          {logPending && <LoadingDisplay message="Loading the log" />}
          {logError && <ErrorDisplay error={logError} />}
          {lines && lines.length === 0 && (
            <EmptyState size="compact" icon={ScrollText} title={ended(deploy) ? "No output recorded" : "Waiting for the runner to pick this up"} />
          )}
          {lines && lines.length > 0 && <LogList lines={lines} keyOf={keyOf} renderLine={renderLine} following={following} onFollowing={setFollowing} />}
        </>
      )}
    </Screen>
  );
};
