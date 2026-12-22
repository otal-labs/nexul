import ShieldQuestion from "lucide-react-native/icons/shield-question-mark";
import { FlatList, View } from "react-native";

import { statusAt } from "@nexul/client-core/approval";

import { ApprovalCard } from "@/components/approvals/ApprovalCard";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { RefreshList } from "@/components/RefreshList";
import { ScreenHeader } from "@/components/ScreenHeader";
import { useFetchTokenApprovals } from "@/hooks/ApprovalHooks";
import { useClockStore } from "@/stores/clockStore";

// A token's newest calls, the screen its approval notice opens; the token's own settings stay in the web app.
export const ApprovalsScreen = ({ tokenId }: { tokenId: string }) => {
  const { data, error, isPending, isRefetching, refetch } = useFetchTokenApprovals(tokenId);
  const now = useClockStore((st) => st.now);
  const waiting = data?.filter((a) => statusAt(a, now) === "pending").length ?? 0;
  const header = (
    <ScreenHeader
      eyebrow={data?.[0]?.token_name}
      title="Calls to approve"
      meta={waiting > 0 ? `${waiting} waiting. Each runs only once you approve it.` : "Nothing waits. Each call runs only once you approve it."}
    />
  );
  const listed = data && data.length > 0;
  return (
    <View className="flex-1 bg-background">
      {!listed && header}
      {isPending && <LoadingDisplay message="Loading the calls" />}
      {error && <ErrorDisplay error={error} notFound="This token is gone or isn't yours." />}
      {data && data.length === 0 && <EmptyState icon={ShieldQuestion} title="No calls from this token" message="A call it asks before shows here while it waits." />}
      {listed && (
        <FlatList
          data={data}
          keyExtractor={(approval) => approval.id}
          ListHeaderComponent={header}
          contentContainerClassName="gap-3 pb-6"
          keyboardShouldPersistTaps="handled"
          renderItem={({ item }) => <ApprovalCard approval={item} />}
          refreshControl={<RefreshList refreshing={isRefetching} onRefresh={() => void refetch()} />}
        />
      )}
    </View>
  );
};
