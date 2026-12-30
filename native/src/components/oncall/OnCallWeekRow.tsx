import { memo, useState } from "react";
import { View } from "react-native";

import { weekNote, type OnCallWeek } from "@nexul/client-core/onCall";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useOnCallWeekAct } from "@/hooks/OnCallHooks";
import { formatShortDay } from "@/lib/time";
import { cn } from "@/lib/utils";

interface OnCallWeekRowProps {
  projectId: string;
  week: OnCallWeek;
  me: string;
  // Everyone in the rotation; the one who has the week is left out.
  people: string[] | undefined;
}

// One week of the rotation: who has it, when and why, and what the viewer can do about it. A week somebody asks them to take stands out.
export const OnCallWeekRow = memo(({ projectId, week, me, people }: OnCallWeekRowProps) => {
  const [picking, setPicking] = useState(false);
  const { mutate, isPending, error } = useOnCallWeekAct(projectId, week);
  // The names go with the request, so a no or a withdrawal later leads back to Hand over.
  const ask = (to: string) => {
    setPicking(false);
    mutate({ ask: to });
  };
  const mine = week.login === me;
  const others = (people ?? []).filter((login) => login !== week.login);
  // Turns change at 00:00 UTC, so a week is named by its UTC days wherever it is read.
  const dates = `${formatShortDay(week.starts_at.slice(0, 10))} to ${formatShortDay(week.ends_at.slice(0, 10))}`;
  const why = weekNote(week, me);
  const askedOfMe = !!me && week.asked === me;
  const canHandOver = mine && !week.asked && others.length > 0;
  return (
    <View className={cn("mx-4 rounded-xl", askedOfMe && "my-1.5 bg-brand-tint pb-4 pt-1")}>
      <Row
        className={askedOfMe ? "px-4" : "px-1"}
        title={mine ? "You" : week.login}
        sub={
          <Text className="text-row text-muted-foreground">
            {dates}
            {why !== "" && ` · ${why}`}
          </Text>
        }
        trailing={
          <>
            {mine && !!week.asked && (
              <Button variant="outline" size="sm" hitSlop={4} disabled={isPending} aria-label={`Withdraw the request for ${dates}`} onPress={() => mutate("withdraw")}>
                <Text>Withdraw</Text>
              </Button>
            )}
            {canHandOver && !picking && (
              <Button variant="outline" size="sm" hitSlop={4} disabled={isPending} aria-label={`Hand over ${dates}`} onPress={() => setPicking(true)}>
                <Text>Hand over</Text>
              </Button>
            )}
            {canHandOver && picking && (
              <Button variant="ghost" size="sm" hitSlop={4} onPress={() => setPicking(false)}>
                <Text>Cancel</Text>
              </Button>
            )}
          </>
        }
      />
      {error && <ErrorDisplay error={error} className={askedOfMe ? "px-4" : "px-1"} />}
      {canHandOver && picking && (
        <View className="flex-row flex-wrap gap-2 px-1 pb-2">
          {others.map((to) => (
            <Button key={to} variant="outline" size="sm" className="min-h-11" disabled={isPending} aria-label={`Ask ${to} to take ${dates}`} onPress={() => ask(to)}>
              <Text>{`Ask ${to}`}</Text>
            </Button>
          ))}
        </View>
      )}
      {askedOfMe && (
        <View className="flex-row gap-2.5 px-4 pt-2">
          <Button variant="outline" className="flex-1 px-3" disabled={isPending} aria-label={`Say no to ${dates}`} onPress={() => mutate("refuse")}>
            <Text>Say no</Text>
          </Button>
          <Button className="flex-1 px-3" disabled={isPending} aria-label={`Take ${dates}`} onPress={() => mutate("take")}>
            <Text>Take the week</Text>
          </Button>
        </View>
      )}
    </View>
  );
});
OnCallWeekRow.displayName = "OnCallWeekRow";
