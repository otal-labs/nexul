import { Stack, useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { ScrollView, View } from "react-native";

import { secretKindLabel, secretScanOf, type SecretFinding } from "@nexul/client-core/secretFindings";
import { shortSha } from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ProjectRevokedGate } from "@/components/project/ProjectRevokedGate";
import { ScreenHeader } from "@/components/ScreenHeader";
import { SwitchChip } from "@/components/SwitchChip";
import { Text } from "@/components/ui/text";
import { useFetchProject } from "@/hooks/ProjectHooks";
import { useFetchSecretFindings, useFetchSecretScans, useRestoreSecretFinding } from "@/hooks/SecretScanHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

const findingWhere = (f: SecretFinding) => `${f.path}:${f.line}`;

// Where, what kind, whether it is certain, and the masked line; never the value.
const FindingRow = ({ finding, first }: { finding: SecretFinding; first: boolean }) => {
  const router = useRouter();
  const restore = useRestoreSecretFinding(finding.project_id);
  const where = findingWhere(finding);
  return (
    <View className={cn("gap-2 px-4 py-3", !first && "border-t border-border")}>
      <Text selectable className={cn("font-mono text-row", finding.dismissed && "text-muted-foreground")}>
        {where}
      </Text>
      <View className="flex-row flex-wrap items-center gap-x-2 gap-y-1">
        <View className={cn("size-2 rounded-full", finding.held ? "bg-destructive" : "bg-muted-foreground")} />
        <Text className="text-row">{finding.held ? "Certain" : "Possible"}</Text>
        <Text className="text-row text-muted-foreground">{secretKindLabel(finding.kind)}</Text>
        <Text className="font-mono text-xs text-muted-foreground">{shortSha(finding.commit)}</Text>
        <Text className="text-xs text-muted-foreground">{formatSendTime(finding.found_at)}</Text>
      </View>
      <Text selectable className="rounded-sm bg-surface-2 px-2 py-1 font-mono text-xs text-muted-foreground">
        {finding.excerpt}
      </Text>
      <Text className="text-row text-muted-foreground">
        {finding.dismissed ? `Dismissed by ${finding.dismissed.by_login || "someone"}: ${finding.dismissed.reason}` : finding.advice}
      </Text>
      {restore.error && <ErrorDisplay error={restore.error} className="px-0" />}
      <View className="flex-row">
        {finding.dismissed && (
          <ActionButton
            permission="repositories:findings"
            projectId={finding.project_id}
            verb="dismiss secret findings"
            name="Restore"
            variant="outline"
            size="sm"
            aria-busy={restore.isPending}
            onPress={() => restore.mutate({ id: finding.id })}
          >
            <Text>{restore.isPending ? "Restoring…" : "Restore"}</Text>
          </ActionButton>
        )}
        {!finding.dismissed && (
          <ActionButton
            permission="repositories:findings"
            projectId={finding.project_id}
            verb="dismiss secret findings"
            name="Dismiss"
            variant="outline"
            size="sm"
            onPress={() => router.push({ pathname: "/board/dismiss-finding", params: { projectId: finding.project_id, id: finding.id, where } })}
          >
            <Text>Dismiss</Text>
          </ActionButton>
        )}
      </View>
    </View>
  );
};

// One repository's secret findings, newest first, with the way to set one aside and bring it back.
export const SecretFindingsScreen = () => {
  const { projectId, owner = "", repo = "" } = useLocalSearchParams<{ projectId: string; owner?: string; repo?: string }>();
  const [dismissed, setDismissed] = useState(false);
  const { data: project } = useFetchProject(projectId);
  const scan = secretScanOf(useFetchSecretScans(projectId).data, owner, repo);
  const { data, error, isPending } = useFetchSecretFindings(projectId, owner, repo, dismissed);

  return (
    <ProjectRevokedGate projectId={projectId}>
      <ScrollView className="flex-1 bg-background" contentContainerClassName="pb-8">
        <Stack.Screen options={{ title: "Secret findings" }} />
        <ScreenHeader eyebrow={project?.name} title={`${owner}/${repo}`} meta="Secret findings" className="pt-2" />
        <View className="gap-4 px-4">
          <Text className="px-1 text-row text-muted-foreground">
            Each is a value a push added to git history. Removing the line keeps it in history: revoke it, then dismiss the finding.
          </Text>
          {scan && !scan.enabled && <Text className="px-1 text-row text-muted-foreground">The scan is off; only an Owner turns it on, on the web.</Text>}
          {scan?.enabled && !!scan.skipped && <Text className="px-1 text-row text-muted-foreground">{`${scan.skipped} not read. Last: ${scan.skip_reason}.`}</Text>}
          <SwitchChip label="Show dismissed" name="Show dismissed findings" on={dismissed} onToggle={() => setDismissed((v) => !v)} />
          {isPending && <LoadingDisplay message="Loading findings" />}
          {error && <ErrorDisplay error={error} notFound="You can't see this repository's secret findings." className="px-0" />}
          {data && data.items.length === 0 && <EmptyRow message="No secrets found." />}
          {data && data.items.length > 0 && (
            <View className="overflow-hidden rounded-xl border border-border bg-card">
              {data.items.map((finding, i) => (
                <FindingRow key={finding.id} finding={finding} first={i === 0} />
              ))}
            </View>
          )}
          {data && data.total > data.items.length && (
            <Text className="px-1 text-xs text-muted-foreground">{`Showing the newest ${data.items.length} of ${data.total}.`}</Text>
          )}
        </View>
      </ScrollView>
    </ProjectRevokedGate>
  );
};
