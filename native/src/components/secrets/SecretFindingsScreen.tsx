import { useLocalSearchParams } from "expo-router";
import { useState } from "react";
import { View } from "react-native";

import { secretScanOf } from "@nexul/client-core/secretFindings";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { Screen } from "@/components/screen/Screen";
import { FindingsFeed } from "@/components/secrets/FindingsFeed";
import { Skeleton } from "@/components/Skeleton";
import { SwitchChip } from "@/components/SwitchChip";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchSecretFindings, useFetchSecretScans } from "@/hooks/SecretScanHooks";

// One repository's secret findings, newest first, with the way to set one aside and bring it back.
export const SecretFindingsScreen = () => {
  const { projectId, owner = "", repo = "" } = useLocalSearchParams<{ projectId: string; owner?: string; repo?: string }>();
  const [dismissed, setDismissed] = useState(false);
  const { data: project } = useFetchProject(projectId);
  const scan = secretScanOf(useFetchSecretScans(projectId).data, owner, repo);
  const { data, error, isPending } = useFetchSecretFindings(projectId, owner, repo, dismissed);

  return (
    <ProjectRevokedGate projectId={projectId}>
      <Screen title={`${owner}/${repo}`}>
        <FindingsFeed
          findings={data?.items ?? []}
          header={
            <>
              <RecordTitle eyebrow={project?.name} title={`${owner}/${repo}`} meta="Secret findings" />
              <View className="gap-3 px-5 pb-4">
                <Text className="text-label text-soft-foreground">
                  Each is a value a push added to git history. Removing the line keeps it in history: revoke it, then dismiss the finding.
                </Text>
                {scan && !scan.enabled && <Text className="text-row text-muted-foreground">The scan is off; only an Owner turns it on, on the web.</Text>}
                {scan?.enabled && !!scan.skipped && <Text className="text-row text-muted-foreground">{`${scan.skipped} not read. Last: ${scan.skip_reason}.`}</Text>}
                <SwitchChip label="Show dismissed" name="Show dismissed findings" on={dismissed} onToggle={() => setDismissed((v) => !v)} />
              </View>
              {isPending && <Skeleton message="Loading findings" rows={3} sub />}
              {error && <ErrorDisplay error={error} notFound="You can't see this repository's secret findings." />}
              {data && data.items.length === 0 && (
                <View className="px-4">
                  <EmptyRow message="No secrets found." />
                </View>
              )}
            </>
          }
          footer={
            <>
              {data && data.total > data.items.length && (
                <Text className="px-5 text-row text-muted-foreground">{`Showing the newest ${data.items.length} of ${data.total}.`}</Text>
              )}
            </>
          }
        />
      </Screen>
    </ProjectRevokedGate>
  );
};
