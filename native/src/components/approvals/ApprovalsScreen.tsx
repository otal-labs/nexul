import { statusAt } from "@nexul/client-core/approval";

import { ApprovalsFeed } from "@/components/approvals/ApprovalsFeed";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { KeyboardRoom } from "@/components/screen/KeyboardRoom";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { ShieldQuestionMark } from "@/components/ui/glyphs";
import { useFetchTokenApprovals } from "@/hooks/ApprovalHooks";
import { useClockStore } from "@/stores/clockStore";

// A token's newest calls, the screen its approval notice opens; the token's own settings stay in the web app.
export const ApprovalsScreen = ({ tokenId }: { tokenId: string }) => {
  const { data, error, isPending, isRefetching, refetch } = useFetchTokenApprovals(tokenId);
  const now = useClockStore((st) => st.now);
  const waiting = data?.filter((a) => statusAt(a, now) === "pending") ?? [];
  const title = (
    <RecordTitle
      eyebrow={data?.[0]?.token_name}
      title="Calls to approve"
      meta={waiting.length > 0 ? `${waiting.length} waiting. Each runs only once you approve it.` : "Nothing waits. Each call runs only once you approve it."}
    />
  );
  const failure = error && <ErrorDisplay error={error} notFound="This token is gone or isn't yours." className="pb-3.5" />;
  const listed = !!data && data.length > 0;
  return (
    <KeyboardRoom>
      <Screen title="Calls to approve">
        {!listed && (
          <ScreenFill>
            {title}
            {isPending && <Skeleton message="Loading the calls" rows={4} mark={20} sub />}
            {failure}
            {data && <EmptyState icon={ShieldQuestionMark} title="No calls from this token" message="A call it asks before shows here while it waits." />}
          </ScreenFill>
        )}
        {listed && (
          <ApprovalsFeed
            approvals={data}
            leadId={waiting[0]?.id}
            header={
              <>
                {title}
                {failure}
              </>
            }
            refreshing={isRefetching}
            onRefresh={() => void refetch()}
          />
        )}
      </Screen>
    </KeyboardRoom>
  );
};
