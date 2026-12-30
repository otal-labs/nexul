import { LegendList } from "@legendapp/list/react-native";
import { useLocalSearchParams } from "expo-router";
import { useCallback, useMemo } from "react";

import { DEPLOY_PAGE_SIZE } from "@nexul/client-core/deployPages";

import { DeployRow } from "@/components/deploys/DeployRow";
import { useOpenDeploy } from "@/components/deploys/StackDeploys";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RefreshList } from "@/components/RefreshList";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen, ScreenFill, useScreenList } from "@/components/screen/Screen";
import { Skeleton } from "@/components/Skeleton";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useDeployStarter } from "@/hooks/DeployHooks";
import { useFetchStack, useFetchStackDeployHistory } from "@/hooks/StackHooks";
import type { Deploy } from "@/models/Stack";

interface ListedDeploy {
  deploy: Deploy;
  starter: string;
}

const History = ({ stackId, name }: { stackId: string; name: string | undefined }) => {
  const { progressViewOffset, ...list } = useScreenList();
  const history = useFetchStackDeployHistory(stackId);
  const starterOf = useDeployStarter();
  const open = useOpenDeploy();
  const deploys = useMemo(() => history.data?.pages.flatMap((p) => p.items) ?? [], [history.data]);
  const total = history.data?.pages.at(-1)?.total ?? 0;
  const rows = deploys.map((deploy): ListedDeploy => ({ deploy, starter: starterOf(deploy) }));
  const renderItem = useCallback(({ item }: { item: ListedDeploy }) => <DeployRow deploy={item.deploy} starter={item.starter} onOpen={open} />, [open]);
  return (
    <>
      {!history.data && (
        <ScreenFill>
          <RecordTitle eyebrow={name} title="Deploys" />
          {history.isPending && <Skeleton message="Loading deploys" sub />}
          {history.error && <ErrorDisplay error={history.error} />}
        </ScreenFill>
      )}
      {history.data && (
        <LegendList
          {...list}
          className="flex-1"
          data={rows}
          keyExtractor={(row) => row.deploy.id}
          estimatedItemSize={56}
          ListHeaderComponent={<RecordTitle eyebrow={name} title="Deploys" />}
          ListFooterComponent={
            history.hasNextPage ? (
              <Button variant="outline" className="mx-5 mt-3" disabled={history.isFetchingNextPage} onPress={() => void history.fetchNextPage()}>
                <Text>{`Show ${Math.min(total - deploys.length, DEPLOY_PAGE_SIZE)} older`}</Text>
              </Button>
            ) : null
          }
          renderItem={renderItem}
          refreshControl={<RefreshList refreshing={history.isRefetching} onRefresh={() => void history.refetch()} progressViewOffset={progressViewOffset} />}
        />
      )}
    </>
  );
};

// Every deploy of one stack, newest first; the stack's own page shows the first five of the same read.
export const StackDeploysScreen = () => {
  const { id } = useLocalSearchParams<{ id: string }>();
  const { data: stack } = useFetchStack(id);
  return (
    <Screen title="Deploys">
      <History stackId={id} name={stack?.name} />
    </Screen>
  );
};
