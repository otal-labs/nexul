import Timer from "lucide-react-native/icons/timer";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { useEffect, useState } from "react";
import { AppState, View } from "react-native";

import { trialCountdown, type DnsTrial } from "@nexul/client-core/dnsTrials";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Icon } from "@/components/ui/icon";
import { FLOAT } from "@/components/ui/capsule";
import { Text } from "@/components/ui/text";
import { useConfirmTrial, useFetchTrials, useRetryTrial } from "@/hooks/DnsTrialHooks";
import { cn } from "@/lib/utils";

// Each second while a trial counts down and the app is in front, as clockStore pauses in the background.
const useSecondsClock = (trials: DnsTrial[]): number => {
  const [now, setNow] = useState(() => Date.now());
  const [active, setActive] = useState(() => AppState.currentState === "active");
  const ticking = active && trials.some((trial) => trial.state === "pending" && Date.parse(trial.deadline) > now);
  useEffect(() => {
    const subscription = AppState.addEventListener("change", (status) => {
      setActive(status === "active");
      setNow(Date.now());
    });
    return () => subscription.remove();
  }, []);
  useEffect(() => {
    if (!ticking) return;
    const timer = setInterval(() => setNow(Date.now()), 1_000);
    return () => clearInterval(timer);
  }, [ticking]);
  return now;
};

// Floats over the bar on every tab, so a person away from a desk can keep an agent's change before the server reverts it.
export const DnsTrialBanner = () => {
  const { data: trials } = useFetchTrials();
  const shown = trials ?? [];
  const now = useSecondsClock(shown);
  if (shown.length === 0) return null;
  return (
    <View className={cn("overflow-hidden rounded-2xl py-1.5", FLOAT)}>
      {shown.map((trial, i) => (
        <View key={trial.id} className={cn(i > 0 && "border-t border-border")}>
          {trial.state === "failed" && <FailedTrialRow trial={trial} />}
          {trial.state !== "failed" && <OpenTrialRow trial={trial} left={Date.parse(trial.deadline) - now} />}
        </View>
      ))}
    </View>
  );
};

const OpenTrialRow = ({ trial, left }: { trial: DnsTrial; left: number }) => {
  const confirm = useConfirmTrial();
  const reverting = trial.state === "reverting" || left <= 0;
  return (
    <View className="gap-2 px-4 py-2.5">
      <View className="flex-row items-center gap-3">
        <Icon as={Timer} size={16} className="text-warning" />
        <View className="min-w-0 flex-1">
          {/* Announced when a trial arrives or starts reverting; the countdown beside it stays out of the live region. */}
          <Text accessibilityLiveRegion="polite" className="text-row">
            <Text className="text-row font-medium">{trial.label}</Text>
            {reverting ? " is on trial. Reverting…" : " is on trial."}
          </Text>
          {!reverting && (
            <Text className="text-row">
              Reverts in <Text className="text-row tabular-nums">{trialCountdown(left)}</Text> unless confirmed.
            </Text>
          )}
        </View>
      </View>
      {!reverting && (
        <View className="flex-row justify-end">
          <ActionButton
            permission="dns:write"
            verb="keep DNS changes"
            name="Keep change"
            size="sm"
            aria-label={`Keep ${trial.label}`}
            disabled={confirm.isPending}
            onPress={() => confirm.mutate(trial.id)}
          >
            <Text>Keep change</Text>
          </ActionButton>
        </View>
      )}
      {confirm.error && <ErrorDisplay error={confirm.error} className="px-0 py-0" />}
    </View>
  );
};

// A failed revert stays until a person retries it or keeps what it left, as on the web.
const FailedTrialRow = ({ trial }: { trial: DnsTrial }) => {
  const confirm = useConfirmTrial();
  const retry = useRetryTrial();
  const busy = confirm.isPending || retry.isPending;
  const left = trial.left ?? [];
  const error = confirm.error ?? retry.error;
  return (
    <View className="gap-2 px-4 py-2.5">
      <View className="flex-row items-center gap-3">
        <Icon as={TriangleAlert} size={16} className="text-destructive" />
        <Text accessibilityLiveRegion="polite" className="min-w-0 flex-1 text-row">
          {"Reverting "}
          <Text className="text-row font-medium">{trial.label}</Text>
          {" failed."}
          {left.length > 0 && ` Still in place: ${left.join(", ")}.`}
        </Text>
      </View>
      <View className="flex-row flex-wrap justify-end gap-2">
        <ActionButton permission="dns:delete" verb="retry DNS reverts" name="Retry revert" size="sm" variant="outline" disabled={busy} onPress={() => retry.mutate(trial.id)}>
          <Text>Retry revert</Text>
        </ActionButton>
        <ActionButton permission="dns:write" verb="keep DNS changes" name="Keep what's left" size="sm" disabled={busy} onPress={() => confirm.mutate(trial.id)}>
          <Text>Keep what&apos;s left</Text>
        </ActionButton>
      </View>
      {error && <ErrorDisplay error={error} className="px-0 py-0" />}
    </View>
  );
};
