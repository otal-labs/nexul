import Timer from "lucide-react-native/icons/timer";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { useEffect, useState } from "react";
import { View } from "react-native";

import { trialCountdown, type DnsTrial } from "@nexul/client-core/dnsTrials";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useConfirmTrial, useFetchTrials, useRetryTrial } from "@/hooks/DnsTrialHooks";
import { cn } from "@/lib/utils";

// The countdown moves each second while a trial runs; the app-wide clock only ticks each minute.
const useSecondsClock = (ticking: boolean): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!ticking) return;
    const timer = setInterval(() => setNow(Date.now()), 1_000);
    return () => clearInterval(timer);
  }, [ticking]);
  return now;
};

// Above the tab bar on every tab, so a person away from a desk can keep an agent's change before the server reverts it.
export const DnsTrialBanner = () => {
  const { data: trials } = useFetchTrials();
  const shown = trials ?? [];
  const now = useSecondsClock(shown.some((trial) => trial.state !== "failed"));
  if (shown.length === 0) return null;
  return (
    <View accessibilityLiveRegion="polite" className="border-t border-border bg-card">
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
        <Text className="min-w-0 flex-1 text-row">
          <Text className="text-row font-medium">{trial.label}</Text>
          {" is on trial. "}
          {!reverting && (
            <>
              Reverts in <Text className="font-mono text-row">{trialCountdown(left)}</Text> unless confirmed.
            </>
          )}
          {reverting && "Reverting…"}
        </Text>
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
        <Text className="min-w-0 flex-1 text-row">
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
