import { Button } from "@/components/ui/button";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { AccessReviewCredentialRow } from "@/components/team/AccessReviewCredentialRow";
import { useFetchAccessReviewCredentials } from "@/hooks/AccessReviewHooks";

// The credentials no person signs in with (tokens, links, feeds, addresses, public pages), stale first, for the Owner.
export const AccessReviewCredentialsSection = ({ staleDays }: { staleDays: number }) => {
  const { data, error, isPending, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchAccessReviewCredentials(staleDays);
  const credentials = data?.pages.flatMap((page) => page.items) ?? [];
  return (
    <section className="space-y-3" aria-labelledby="access-review-credentials-title">
      <div className="space-y-1">
        <Microheader id="access-review-credentials-title">Other credentials</Microheader>
        <p className="text-sm text-muted-foreground">
          Tokens, links, feeds and public pages no one signs in with. Stale means its recorded use stopped {staleDays} days ago or more.
        </p>
      </div>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && credentials.length === 0 && <EmptyRow>No other credentials.</EmptyRow>}
      {credentials.length > 0 && (
        <ul aria-label="Other credentials" className={settingsListClass}>
          {credentials.map((credential) => (
            <AccessReviewCredentialRow key={`${credential.kind}:${credential.id}`} credential={credential} />
          ))}
        </ul>
      )}
      {hasNextPage && (
        <Button type="button" variant="ghost" size="sm" loading={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          Show more
        </Button>
      )}
    </section>
  );
};
