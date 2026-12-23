import { useState } from "react";
import { View } from "react-native";

import { weekNote, type OnCallWeek } from "@nexul/client-core/onCall";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useOnCallWeekAct } from "@/hooks/OnCallHooks";
import { formatShortDay } from "@/lib/time";

interface OnCallWeekCardProps {
  projectId: string;
  week: OnCallWeek;
  me: string;
  others: string[];
}

// One week of the rotation: who has it and why, and what the viewer can do about it.
export const OnCallWeekCard = ({ projectId, week, me, others }: OnCallWeekCardProps) => {
  const [picking, setPicking] = useState(false);
  const { mutate, isPending, error } = useOnCallWeekAct(projectId, week);
  // The names go with the request, so a no or a withdrawal later leads back to Hand over.
  const ask = (to: string) => {
    setPicking(false);
    mutate({ ask: to });
  };
  const mine = week.login === me;
  // Turns change at 00:00 UTC, so a week is named by its UTC days wherever it is read.
  const dates = `${formatShortDay(week.starts_at.slice(0, 10))} to ${formatShortDay(week.ends_at.slice(0, 10))}`;
  const why = weekNote(week, me);
  return (
    <View className="mx-4 gap-3 rounded-xl border border-border bg-card p-4">
      <View className="gap-1">
        <Text className="font-mono text-xs text-muted-foreground">{dates}</Text>
        <Text className="text-body font-semibold">{mine ? "You" : week.login}</Text>
        {why !== "" && <Text className="text-sm text-muted-foreground">{why}</Text>}
      </View>
      {error && <ErrorDisplay error={error} className="px-0" />}
      {!!me && week.asked === me && (
        <View className="flex-row flex-wrap gap-2">
          <Button variant="outline" className="grow" disabled={isPending} aria-label={`Say no to ${dates}`} onPress={() => mutate("refuse")}>
            <Text>Say no</Text>
          </Button>
          <Button className="grow" disabled={isPending} aria-label={`Take ${dates}`} onPress={() => mutate("take")}>
            <Text>Take the week</Text>
          </Button>
        </View>
      )}
      {mine && !!week.asked && (
        <Button variant="outline" disabled={isPending} aria-label={`Withdraw the request for ${dates}`} onPress={() => mutate("withdraw")}>
          <Text>Withdraw</Text>
        </Button>
      )}
      {mine && !week.asked && others.length > 0 && !picking && (
        <Button variant="outline" disabled={isPending} aria-label={`Hand over ${dates}`} onPress={() => setPicking(true)}>
          <Text>Hand over</Text>
        </Button>
      )}
      {mine && !week.asked && picking && (
        <View className="gap-2">
          {others.map((to) => (
            <Button key={to} variant="outline" disabled={isPending} aria-label={`Ask ${to} to take ${dates}`} onPress={() => ask(to)}>
              <Text>{`Ask ${to}`}</Text>
            </Button>
          ))}
          <Button variant="ghost" onPress={() => setPicking(false)}>
            <Text>Cancel</Text>
          </Button>
        </View>
      )}
    </View>
  );
};
