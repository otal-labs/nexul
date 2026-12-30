import { LegendList } from "@legendapp/list/react-native";
import { useCallback, type ReactElement } from "react";

import type { Approval } from "@nexul/client-core/approval";

import { ApprovalCard } from "@/components/approvals/ApprovalCard";
import { RefreshList } from "@/components/RefreshList";
import { useScreenList } from "@/components/screen/Screen";

interface ApprovalsFeedProps {
  approvals: Approval[];
  // The first call still waiting.
  leadId: string | undefined;
  header: ReactElement;
  refreshing: boolean;
  onRefresh: () => void;
}

export const ApprovalsFeed = ({ approvals, leadId, header, refreshing, onRefresh }: ApprovalsFeedProps) => {
  const { progressViewOffset, ...list } = useScreenList();
  const renderItem = useCallback(({ item }: { item: Approval }) => <ApprovalCard approval={item} lead={item.id === leadId} />, [leadId]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={approvals}
      keyExtractor={(approval) => approval.id}
      renderItem={renderItem}
      estimatedItemSize={130}
      // A reason half typed stays with its own call.
      recycleItems={false}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={header}
      refreshControl={<RefreshList refreshing={refreshing} onRefresh={onRefresh} progressViewOffset={progressViewOffset} />}
    />
  );
};
