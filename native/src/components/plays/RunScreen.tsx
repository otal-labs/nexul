import { useFocusEffect, useLocalSearchParams, useNavigation, useRouter } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { View } from "react-native";

import { answeredWait, isTrailActive } from "@nexul/client-core/trail";

import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RunContinueComposer, RunSteerComposer } from "@/components/plays/RunComposer";
import { RunQuestionCard } from "@/components/plays/RunQuestionCard";
import { RunStatus } from "@/components/plays/RunStatus";
import { RunTranscript } from "@/components/plays/RunTranscript";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { RecordSkeleton } from "@/components/Skeleton";
import { CapsuleButton } from "@/components/ui/capsule";
import { CircleQuestionMark, Ellipsis, OctagonPause, TriangleAlert } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { fetchOwnWaitingRun, useCanActOnRun, useFetchTrail, useStopRun } from "@/hooks/TrailHooks";
import { useRunTarget } from "@/hooks/useRunTarget";
import { runTargetRoute, WAITING_RUN, type PlayType, type RunTab } from "@/models/Play";
import type { Trail } from "@/models/Trail";
import { useRunNoticeStore } from "@/stores/runNoticeStore";

// The transcript's last line can already be the reason, which then isn't said twice.
const endsOn = (trail: Trail, reason: string) => trail.activity.at(-1)?.summary.replace(/\.$/, "") === reason.replace(/\.$/, "");

const GONE = "This run doesn't exist, or you can't see it.";

interface RunHeadProps {
  trail: Trail;
  asks: boolean;
  // A read or a Stop that failed, over what is still on screen.
  error: Error | null;
}

// What runs on what and how it stands, then whatever it needs a person for: the server's notice, a question, or why it ended.
const RunHead = ({ trail, asks, error }: RunHeadProps) => {
  const target = useRunTarget(trail);
  const notice = useRunNoticeStore((s) => s.notices[trail.id]);
  return (
    <>
      <RecordTitle eyebrow={target} title={trail.play_label} meta={<RunStatus trail={trail} />} />
      {error && <ErrorDisplay error={error} notFound={GONE} className="pb-4" />}
      {notice && (
        <View accessible role="alert" className="mx-4 mb-4 flex-row items-start gap-3 rounded-xl bg-card px-4 py-3">
          <Icon as={TriangleAlert} className="mt-0.5 size-[18px] text-warning" />
          <Text className="flex-1 text-label">{notice}</Text>
        </View>
      )}
      {trail.last_error !== "" && !isTrailActive(trail.state) && !endsOn(trail, trail.last_error) && (
        <Text selectable className="px-5 pb-4 text-label text-soft-foreground">
          {trail.last_error}
        </Text>
      )}
      {asks && (
        <View className="px-4 pb-4">
          <RunQuestionCard trail={trail} />
        </View>
      )}
    </>
  );
};

// A steer while it works, for its starter or, once they allow it, a teammate; a next turn once it has ended, for whoever may act on it.
const useRunComposer = (trail: Trail, tab: RunTab, canAct: boolean) => {
  const { data: me } = useFetchMe(true);
  const steers = me?.user.id === trail.starter_id || (trail.teammates_steer ?? false);
  if (trail.state === "running") return steers && <RunSteerComposer trailId={trail.id} />;
  return !isTrailActive(trail.state) && canAct && <RunContinueComposer trailId={trail.id} tab={tab} />;
};

const RunView = ({ trail, tab, error }: { trail: Trail; tab: RunTab; error: Error | null }) => {
  const router = useRouter();
  const canAct = useCanActOnRun(trail);
  const stop = useStopRun();
  const composer = useRunComposer(trail, tab, canAct);
  const asks = trail.state === "waiting" && !!trail.question && !answeredWait(trail.state, trail.question);
  return (
    <KeyboardRoom>
      <Screen
        title={trail.play_label}
        actions={
          <>
            {isTrailActive(trail.state) && canAct && (
              <CapsuleButton icon={OctagonPause} label={stop.isPending ? "Stopping the run" : "Stop run"} disabled={stop.isPending} onPress={() => stop.mutate(trail.id)} />
            )}
            <CapsuleButton icon={Ellipsis} label="About this run" onPress={() => router.push({ pathname: "/run-details", params: { id: trail.id } })} />
          </>
        }
        footer={composer}
      >
        <RunTranscript trail={trail} asks={asks} header={<RunHead trail={trail} asks={asks} error={stop.error ?? error} />} />
      </Screen>
    </KeyboardRoom>
  );
};

// One run of a play, followed live: its frames patch the cached run, so the steps, the question and the end land here.
const KnownRun = ({ id, tab }: { id: string; tab: RunTab }) => {
  const { data: trail, error, isPending } = useFetchTrail(id);
  return (
    <>
      {!trail && (
        <Screen title="Run">
          <ScreenFill>
            {isPending && <RecordSkeleton message="Loading the run" />}
            {error && <ErrorDisplay error={error} notFound={GONE} />}
          </ScreenFill>
        </Screen>
      )}
      {trail && <RunView key={trail.id} trail={trail} tab={tab} error={error} />}
    </>
  );
};

interface FindRunProps {
  tab: RunTab;
  type: PlayType;
  target: string;
}

// Opened by a "Needs your answer" notice; a question answered since, or a run that can't be read, gives way to the target.
const FindWaitingRun = ({ tab, type, target }: FindRunProps) => {
  const router = useRouter();
  const navigation = useNavigation();
  const [none, setNone] = useState(false);
  const [failed, setFailed] = useState<Error>();
  const instead = runTargetRoute(tab, type, target);
  useEffect(() => {
    let open = true;
    void fetchOwnWaitingRun(type, target)
      .catch((error: Error) => {
        if (open) setFailed(error);
        return undefined;
      })
      .then((run) => {
        if (!open) return;
        if (run) return navigation.setParams({ id: run.id } as never);
        setNone(true);
      });
    return () => {
      open = false;
    };
  }, [navigation, type, target]);
  // Only while it is in front: someone who moved on meanwhile is not pulled back.
  useFocusEffect(
    useCallback(() => {
      if (!none || !instead) return;
      if (instead.startsWith(`/${tab}/`)) return router.replace(instead);
      router.back();
      router.push(instead, { withAnchor: true });
    }, [none, instead, tab, router]),
  );
  return (
    <Screen title="Run">
      <ScreenFill>
        {(!none || instead) && <RecordSkeleton message="Loading the run" />}
        {none && !instead && failed && <ErrorDisplay error={failed} />}
        {none && !instead && !failed && <EmptyState icon={CircleQuestionMark} title="Nothing to answer" message="The question was answered, or its run has ended." />}
      </ScreenFill>
    </Screen>
  );
};

export const RunScreen = ({ tab }: { tab: RunTab }) => {
  const { id, type, target } = useLocalSearchParams<{ id: string; type?: PlayType; target?: string }>();
  if (id === WAITING_RUN && type && target) return <FindWaitingRun tab={tab} type={type} target={target} />;
  return <KnownRun id={id} tab={tab} />;
};
