import { useRouter } from "expo-router";
import { memo } from "react";
import { View } from "react-native";

import { secretKindLabel, type SecretFinding } from "@nexul/client-core/secretFindings";
import { shortSha } from "@nexul/client-core/ticketEvidence";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useRestoreSecretFinding } from "@/hooks/SecretScanHooks";
import { formatSendTime } from "@/lib/time";
import { cn } from "@/lib/utils";

// Where, what kind, whether it is certain, and the masked line; never the value. What to do about it stands beside Dismiss.
export const FindingRow = memo(({ finding }: { finding: SecretFinding }) => {
  const router = useRouter();
  const restore = useRestoreSecretFinding(finding.project_id);
  const where = `${finding.path}:${finding.line}`;
  return (
    <Well className="mx-4 mb-3 gap-2 px-4 py-3.5">
      <Text selectable className={cn("font-mono text-row", finding.dismissed && "text-muted-foreground")}>
        {where}
      </Text>
      <View className="flex-row flex-wrap items-center gap-x-2 gap-y-0.5">
        <View className={cn("size-2 rounded-full", finding.held ? "bg-destructive" : "bg-muted-foreground")} />
        <Text className="text-row">{finding.held ? "Certain" : "Possible"}</Text>
        <Text className="text-row text-muted-foreground">{secretKindLabel(finding.kind)}</Text>
        <Text className="font-mono text-micro text-muted-foreground">{shortSha(finding.commit)}</Text>
        <Text className="text-row tabular-nums text-muted-foreground">{formatSendTime(finding.found_at)}</Text>
      </View>
      <Text selectable className="overflow-hidden rounded-md bg-secondary px-2.5 py-1.5 font-mono text-micro text-soft-foreground">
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
            hitSlop={4}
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
            hitSlop={4}
            onPress={() => router.push({ pathname: "/board/dismiss-finding", params: { projectId: finding.project_id, id: finding.id, where } })}
          >
            <Text>Dismiss</Text>
          </ActionButton>
        )}
      </View>
    </Well>
  );
});
FindingRow.displayName = "FindingRow";
