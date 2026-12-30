import { CALENDAR_FEED_LEAD, CALENDAR_FEED_OFF, CALENDAR_FEED_RESET, madeFeedURL } from "@nexul/client-core/calendar";
import { useState } from "react";
import { ScrollView, useWindowDimensions, View } from "react-native";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { OneTimeAddress } from "@/components/OneTimeAddress";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useDeleteCalendarFeed, useFetchCalendarFeed, useMakeCalendarFeed } from "@/hooks/CalendarHooks";
import { instanceAddress } from "@/lib/instanceAddress";
import { formatDayLabel } from "@/lib/time";
import { useSessionStore } from "@/stores/sessionStore";

type Confirming = typeof CALENDAR_FEED_RESET | typeof CALENDAR_FEED_OFF;

// The person's own subscription link for another calendar app: made, reset or turned off, its address shown only when made.
export const CalendarFeedSheet = () => {
  const feed = useFetchCalendarFeed();
  const make = useMakeCalendarFeed();
  const remove = useDeleteCalendarFeed();
  const [confirming, setConfirming] = useState<Confirming>();
  const host = useSessionStore((s) => s.host);
  const made = madeFeedURL(make.data, feed.data);
  const address = made && instanceAddress(made, host);
  const busy = make.isPending || remove.isPending;
  // Android grows a fitted sheet only partly when a new address or confirm lands, so the body keeps one height and scrolls, its foot above the gesture bar.
  const height = useWindowDimensions().height * 0.55;

  const confirm = () => {
    setConfirming(undefined);
    if (confirming === CALENDAR_FEED_RESET) {
      make.mutate();
      return;
    }
    make.reset();
    remove.mutate();
  };

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title="Subscribe in your calendar" className="px-0 pb-0" />
      <ScrollView style={{ height }} contentContainerClassName="gap-4">
        <Text className="text-body text-soft-foreground">{CALENDAR_FEED_LEAD}</Text>
        {feed.isPending && <LoadingDisplay message="Loading your calendar link" />}
        {feed.error && <ErrorDisplay error={feed.error} className="px-0" />}
        {(make.error ?? remove.error) && <ErrorDisplay error={make.error ?? remove.error} className="px-0" />}
        {address && <OneTimeAddress address={address} what="calendar link" />}
        {feed.data && !feed.data.on && (
          <Button aria-busy={busy} disabled={busy} onPress={() => make.mutate()}>
            <Text>{make.isPending ? "Making…" : "Make a link"}</Text>
          </Button>
        )}
        {feed.data?.on && !confirming && (
          <View className="gap-2">
            {feed.data.created_at && <Text className="text-row text-muted-foreground">On since {formatDayLabel(feed.data.created_at)}</Text>}
            <View className="flex-row flex-wrap gap-2">
              <Button variant="outline" size="sm" aria-busy={make.isPending} disabled={busy} onPress={() => setConfirming(CALENDAR_FEED_RESET)}>
                <Text>{make.isPending ? "Resetting…" : "Reset link"}</Text>
              </Button>
              <Button variant="ghost" size="sm" aria-busy={remove.isPending} disabled={busy} onPress={() => setConfirming(CALENDAR_FEED_OFF)}>
                <Text>{remove.isPending ? "Turning off…" : "Turn off"}</Text>
              </Button>
            </View>
          </View>
        )}
        {feed.data?.on && confirming && (
          <View className="gap-3 rounded-xl bg-popover-card p-4">
            <Text className="text-body font-medium">{confirming.title}</Text>
            <Text className="-mt-2 text-label text-muted-foreground">{confirming.message}</Text>
            <View className="flex-row flex-wrap gap-2">
              <Button size="sm" variant={confirming === CALENDAR_FEED_OFF ? "destructive" : "default"} onPress={confirm}>
                <Text>{confirming.confirmLabel}</Text>
              </Button>
              <Button size="sm" variant="outline" onPress={() => setConfirming(undefined)}>
                <Text>Keep it</Text>
              </Button>
            </View>
          </View>
        )}
      </ScrollView>
    </SheetBody>
  );
};
