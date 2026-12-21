import { Stack } from "expo-router";
import { useState } from "react";
import { ScrollView, View } from "react-native";

import { STALE_DAYS } from "@nexul/client-core/accessReview";

import { AccessReviewRow } from "@/components/access/AccessReviewRow";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ScreenHeader } from "@/components/ScreenHeader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useFetchAccessReview } from "@/hooks/AccessReviewHooks";

// Every account on the instance, stale first over a 30, 60 or 90 day window, with the account actions on each row.
export const AccessReviewScreen = () => {
  const [staleDays, setStaleDays] = useState<number>(STALE_DAYS[0]);
  const { data, error, isPending, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchAccessReview(staleDays);
  const people = data?.pages.flatMap((page) => page.items) ?? [];

  return (
    <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
      <Stack.Screen options={{ title: "Access review" }} />
      <ScreenHeader eyebrow="Instance" title="Access review" meta="Every account, stale first" className="pt-2" />
      <View className="gap-4 px-4">
        <Text className="px-1 text-row text-muted-foreground">
          Stale: no sign-in or token use, or a token unused, for {staleDays} days. Nothing is removed until you press it.
        </Text>
        <ToggleGroup type="single" variant="outline" value={String(staleDays)} onValueChange={(next) => next && setStaleDays(Number(next))} aria-label="Unused for">
          {STALE_DAYS.map((days, i) => (
            <ToggleGroupItem key={days} value={String(days)} isFirst={i === 0} isLast={i === STALE_DAYS.length - 1} className="min-h-11 flex-1">
              <Text>{days} days</Text>
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        {isPending && <LoadingDisplay message="Loading accounts" />}
        {error && <ErrorDisplay error={error} notFound="You can't review this instance's accounts." className="px-0" />}
        {data && people.length === 0 && <EmptyRow message="No accounts to review." />}
        {people.length > 0 && (
          <View aria-label="Access review" className="overflow-hidden rounded-xl border border-border bg-card">
            {people.map((person, i) => (
              <AccessReviewRow key={person.id} person={person} first={i === 0} />
            ))}
          </View>
        )}
        {hasNextPage && (
          <Button variant="ghost" aria-busy={isFetchingNextPage} disabled={isFetchingNextPage} onPress={() => void fetchNextPage()}>
            <Text>Show more</Text>
          </Button>
        )}
        {data && <Text className="px-1 text-row text-muted-foreground">Credentials no person signs in with, such as share links and integration tokens, are reviewed on the web, by the Owner.</Text>}
      </View>
    </ScrollView>
  );
};
