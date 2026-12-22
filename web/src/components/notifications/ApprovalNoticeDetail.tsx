import { statusAt } from "@nexul/client-core/approval";

import { ApprovalCard } from "@/components/approvals/ApprovalCard";
import { DenyAllWaitingButton } from "@/components/approvals/DenyAllWaitingButton";
import { Container } from "@/components/Container";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { useFetchTokenApprovals } from "@/hooks/ApprovalHooks";
import { useNow } from "@/hooks/useNow";

// A token's notice opens its newest calls in the inbox pane, where each waiting one is approved or denied.
export const ApprovalNoticeDetail = ({ tokenId }: { tokenId: string }) => {
  const { data, error, isPending } = useFetchTokenApprovals(tokenId);
  const now = useNow(!!data?.some((a) => a.status === "pending" || a.status === "approved"));
  const approvals = data?.map((a) => ({ ...a, status: statusAt(a, now) }));
  const waiting = approvals?.filter((a) => a.status === "pending").length ?? 0;
  return (
    <Container className="max-w-2xl space-y-4 py-6">
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {waiting > 1 && <DenyAllWaitingButton tokenId={tokenId} waiting={waiting} />}
      {approvals && approvals.length === 0 && <NoDataDisplay message="No calls from this token are waiting." />}
      {approvals && approvals.map((approval) => <ApprovalCard key={approval.id} approval={approval} />)}
    </Container>
  );
};
