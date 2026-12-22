import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { settingsListClass, SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { useFetchAccessReviewReminder, useFetchAccessReviewSignOffs, useSetAccessReviewReminder, useSignOffAccessReview } from "@/hooks/AccessReviewHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { AccessReviewSignOff } from "@/models/AccessReview";
import { formatFullTime } from "@/utils/TimeUtility";

const AccessReviewSignOffRow = ({ signOff: { signed_off_by: by, signed_off_at: at } }: { signOff: AccessReviewSignOff }) => (
  <li className="flex min-w-0 items-center gap-4 py-2 text-sm">
    <span dir="auto" className="min-w-0 flex-1 truncate" title={by.login}>
      Signed off by {by.name || by.login || "a deleted account"}
    </span>
    <time dateTime={at} className="shrink-0 text-xs text-muted-foreground tabular-nums">
      {formatFullTime(at)}
    </time>
  </li>
);

// Ends the review for the Owner: record that it was done, switch the monthly reminder, and read back every earlier one.
export const AccessReviewSignOffSection = () => {
  const { data, error, isPending, hasNextPage, fetchNextPage, isFetchingNextPage } = useFetchAccessReviewSignOffs();
  const reminder = useFetchAccessReviewReminder();
  const setReminder = useSetAccessReviewReminder();
  const signOff = useSignOffAccessReview();
  const { open: confirm } = useConfirmationDialog();
  const signOffs = data?.pages.flatMap((page) => page.items) ?? [];

  const ask = async () => {
    const sure = await confirm({ title: "Sign off this review?", message: "Your name and the time are recorded. A sign-off can't be edited or deleted.", confirmLabel: "Sign off", destructive: false });
    if (sure) signOff.mutate();
  };

  return (
    <section className="space-y-3" aria-labelledby="access-review-sign-off-title">
      <Microheader id="access-review-sign-off-title">Sign-off</Microheader>
      <SettingsRows>
        <SettingsRow label="Finish this review" description="Records that you checked who holds what. It changes nobody's access.">
          <Button type="button" variant="outline" size="sm" loading={signOff.isPending} onClick={() => void ask()}>
            Sign off
          </Button>
        </SettingsRow>
        <SettingsRow label="Monthly reminder" htmlFor="access-review-reminder-on" description="An inbox item for every Owner on the 1st of each month.">
          {reminder.error && <ErrorDisplay error={reminder.error} />}
          {reminder.data && (
            <Switch id="access-review-reminder-on" checked={reminder.data.on} disabled={setReminder.isPending} onCheckedChange={(on) => setReminder.mutate(on)} />
          )}
        </SettingsRow>
      </SettingsRows>
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {data && signOffs.length === 0 && <p className="text-xs text-muted-foreground">No review signed off yet.</p>}
      {signOffs.length > 0 && (
        <ul aria-label="Signed-off reviews" className={settingsListClass}>
          {signOffs.map((one) => (
            <AccessReviewSignOffRow key={one.id} signOff={one} />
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
