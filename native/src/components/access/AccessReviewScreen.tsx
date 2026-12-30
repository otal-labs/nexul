import { LegendList } from "@legendapp/list/react-native";
import { useCallback, useMemo, useState } from "react";

import { STALE_DAYS, type AccessReviewPerson } from "@nexul/client-core/accessReview";

import { AccessReviewRow } from "@/components/access/AccessReviewRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, useScreenList } from "@/components/screen/Screen";
import { Segments } from "@/components/Segments";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchAccessReview } from "@/hooks/AccessReviewHooks";

const Review = () => {
  const { progressViewOffset: _pull, ...list } = useScreenList();
  const [staleDays, setStaleDays] = useState<number>(STALE_DAYS[0]);
  const [openId, setOpenId] = useState("");
  const { data, error, isPending, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchAccessReview(staleDays);
  const people = useMemo(() => data?.pages.flatMap((page) => page.items) ?? [], [data]);
  const toggle = useCallback((id: string) => setOpenId((now) => (now === id ? "" : id)), []);
  const renderItem = useCallback(({ item }: { item: AccessReviewPerson }) => <AccessReviewRow person={item} open={item.id === openId} onToggle={toggle} />, [openId, toggle]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={people}
      keyExtractor={(person) => person.id}
      estimatedItemSize={60}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={
        <>
          <RecordTitle eyebrow="Instance" title="Access review" meta="Every account, stale first" />
          <Segments
            label="Unused for"
            value={String(staleDays)}
            onChange={(next) => setStaleDays(Number(next))}
            segments={STALE_DAYS.map((days) => ({ value: String(days), label: `${days} days` }))}
          />
          <Text className="px-5 pb-2 pt-1 text-row text-muted-foreground">
            Stale: no sign-in or token use, or a token unused, for {staleDays} days. Nothing is removed until you press it.
          </Text>
        </>
      }
      ListEmptyComponent={
        <>
          {isPending && <Skeleton message="Loading accounts" mark={38} sub />}
          {error && <ErrorDisplay error={error} notFound="You can't review this instance's accounts." />}
          {data && <Text className="px-5 py-2 text-label text-muted-foreground">No accounts to review.</Text>}
        </>
      }
      ListFooterComponent={
        <>
          {hasNextPage && (
            <Button variant="outline" className="mx-5 my-3" aria-busy={isFetchingNextPage} disabled={isFetchingNextPage} onPress={() => void fetchNextPage()}>
              <Text>Show more</Text>
            </Button>
          )}
          {data && <Text className="px-5 py-2 text-row text-muted-foreground">Credentials no person signs in with, such as share links and integration tokens, are reviewed on the web, by the Owner.</Text>}
        </>
      }
      renderItem={renderItem}
    />
  );
};

// Every account on the instance, stale first over a 30, 60 or 90 day window, with the account actions a tap away on each.
export const AccessReviewScreen = () => (
  <Screen title="Access review">
    <Review />
  </Screen>
);
