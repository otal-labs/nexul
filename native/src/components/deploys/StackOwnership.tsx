import { View } from "react-native";

import { codeOwnersCounts, codeOwnersWhere, roleRotaLabel, ruleMatch, ruleOwnerLabel, type CodeOwnersFile, type OwnershipView } from "@nexul/client-core/stackOwnership";

import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { Text } from "@/components/ui/text";
import { useFetchStackOwnership } from "@/hooks/StackHooks";
import { cn } from "@/lib/utils";

// Read-only: who new crash and error tickets go to; changing it stays in the web app's stack settings.
export const StackOwnership = ({ stackId }: { stackId: string }) => {
  const { data: view, error, isPending } = useFetchStackOwnership(stackId);
  return (
    <View className="gap-2">
      <Microheader className="px-1">Ownership</Microheader>
      {isPending && <LoadingDisplay message="Loading ownership" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {view && <OwnershipCard view={view} />}
      {view && view.rules.length === 0 && <EmptyRow message="No owner rules." />}
      {view && view.rules.length > 0 && (
        <View className="overflow-hidden rounded-xl border border-border bg-card" aria-label="Owner rules">
          {view.rules.map((rule, i) => {
            const { kind, match } = ruleMatch(rule);
            return (
              <View key={`${match}-${rule.owner ?? rule.role}-${i}`} className={cn("gap-0.5 px-4 py-3", i > 0 && "border-t border-border")}>
                <Text className="text-xs text-muted-foreground">{kind}</Text>
                <Text className="text-row">
                  <Text className="font-mono text-row">{match}</Text>
                  <Text className="text-row text-muted-foreground"> → </Text>
                  {ruleOwnerLabel(rule, view.roles)}
                </Text>
              </View>
            );
          })}
        </View>
      )}
      <Text className="px-1 text-row text-muted-foreground">
        A new crash or error ticket goes to the last matching rule, then CODEOWNERS, then the owner. Change it in the web app, under the stack&apos;s settings.
      </Text>
    </View>
  );
};

const ownerLabel = (view: OwnershipView) => view.owner || (view.owner_role ? roleRotaLabel(view.roles, view.owner_role) : "");

const OwnershipCard = ({ view }: { view: OwnershipView }) => (
  <View className="overflow-hidden rounded-xl border border-border bg-card">
    <FactRow first label="Owner">
      <Text className={cn("shrink text-right text-row", !ownerLabel(view) && "text-muted-foreground")}>{ownerLabel(view) || "Nobody"}</Text>
    </FactRow>
    <FactRow label="CODEOWNERS">
      <View className={cn("size-2 rounded-full", view.codeowners ? "bg-success" : "bg-muted-foreground")} />
      <Text className="text-row">{view.codeowners ? "On" : "Off"}</Text>
    </FactRow>
    {view.codeowners_file && <CodeOwnersSummary file={view.codeowners_file} />}
  </View>
);

// The file's state in a line, then every owner in it that maps to nobody here; mapped ones need no attention.
const CodeOwnersSummary = ({ file }: { file: CodeOwnersFile }) => {
  const where = codeOwnersWhere(file);
  return (
    <View className="gap-1.5 border-t border-border px-4 py-3">
      {file.problem && <Text className="text-row text-warning">{`CODEOWNERS of ${where} can't be used: ${file.problem}`}</Text>}
      {!file.problem && !file.found && <Text className="text-row text-muted-foreground">{`${where} has no CODEOWNERS.`}</Text>}
      {!file.problem && file.found && (
        <Text className="text-row text-muted-foreground">
          {`${where}: ${codeOwnersCounts(file)}.`}
        </Text>
      )}
      {!file.problem && file.found && file.unmapped.length === 0 && <Text className="text-row">Every owner maps to a member.</Text>}
      {!file.problem && file.found && file.unmapped.length > 0 && (
        <View className="gap-1" aria-label="Unmapped owners">
          <Text className="text-row text-warning">{file.unmapped.length === 1 ? "1 owner maps to nobody:" : `${file.unmapped.length} owners map to nobody:`}</Text>
          {file.unmapped.map((owner) => (
            <Text key={owner} selectable className="font-mono text-xs">
              {owner}
            </Text>
          ))}
          <Text className="text-xs text-muted-foreground">A GitHub user maps once they link that account to sign in here.</Text>
        </View>
      )}
    </View>
  );
};
