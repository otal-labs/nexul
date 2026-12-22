import { useSearchParams } from "react-router";

import { STALE_DAYS } from "@nexul/client-core/accessReview";

import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { AccessReviewCredentialsSection } from "@/components/team/AccessReviewCredentialsSection";
import { AccessReviewRow } from "@/components/team/AccessReviewRow";
import { AccessReviewSignOffSection } from "@/components/team/AccessReviewSignOffSection";
import { useIsInstanceOwner } from "@/hooks/AccessHooks";
import { useFetchAccessReview } from "@/hooks/AccessReviewHooks";

// The window lives in ?stale= so a review is linkable; anything else reads as the 30 days a monthly review covers.
export const AccessReviewFeed = () => {
  const [params, setParams] = useSearchParams();
  const asked = Number(params.get("stale"));
  const staleDays = STALE_DAYS.find((days) => days === asked) ?? STALE_DAYS[0];
  const { data, error, isPending, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchAccessReview(staleDays);
  const people = data?.pages.flatMap((page) => page.items) ?? [];
  const owner = useIsInstanceOwner();
  const unseen = people.some((person) => !person.signed_in_at);

  const choose = (next: string) =>
    next &&
    setParams(
      (current) => {
        const updated = new URLSearchParams(current);
        updated.set("stale", next);
        return updated;
      },
      { replace: true },
    );

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
        <span>Stale first: no sign-in or token use, or a token unused, for {staleDays} days. Nothing is removed until you press it.</span>
        <ToggleGroup type="single" variant="segmented" size="xs" aria-label="Unused for" value={String(staleDays)} onValueChange={choose} className="ml-auto">
          {STALE_DAYS.map((days) => (
            <ToggleGroupItem key={days} value={String(days)}>
              {days} days
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      </div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && people.length === 0 && <EmptyRow>No accounts to review.</EmptyRow>}
      {people.length > 0 && (
        <ul aria-label="Access review" className={settingsListClass}>
          {people.map((person) => (
            <AccessReviewRow key={person.id} person={person} />
          ))}
        </ul>
      )}
      {unseen && (
        <p className="text-xs text-muted-foreground">
          No sign-in recorded: they never signed in, or signed out before sign-in times were kept.
        </p>
      )}
      {hasNextPage && (
        <Button type="button" variant="ghost" size="sm" loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          Show more
        </Button>
      )}
      {owner && <AccessReviewCredentialsSection staleDays={staleDays} />}
      {owner && <AccessReviewSignOffSection />}
    </div>
  );
};
