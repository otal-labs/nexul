import { View } from "react-native";

import { codeOwnersCounts, codeOwnersWhere, roleRotaLabel, ruleMatch, ruleOwnerLabel, type CodeOwnersFile, type OwnershipView } from "@nexul/client-core/stackOwnership";

import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { FactRow } from "@/components/FactRow";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchStackOwnership } from "@/hooks/StackHooks";
import { cn } from "@/lib/utils";

// Read-only: who new crash and error tickets go to; changing it stays in the web app's stack settings.
export const StackOwnership = ({ stackId }: { stackId: string }) => {
  const { data: view, error, isPending } = useFetchStackOwnership(stackId);
  return (
    <View className="pb-2">
      {isPending && <Skeleton message="Loading ownership" rows={2} mark={9} className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4" />}
      {view && <OwnershipFacts view={view} />}
      {view && view.rules.length === 0 && <Text className="px-4 py-2 text-label text-muted-foreground">No owner rules.</Text>}
      {view && view.rules.length > 0 && (
        <View aria-label="Owner rules">
          {view.rules.map((rule, i) => {
            const { kind, match } = ruleMatch(rule);
            return (
              <View key={`${match}-${rule.owner ?? rule.role}-${i}`} className="px-4 py-2">
                <Text className="text-row text-muted-foreground">{kind}</Text>
                <Text className="text-label">
                  <Text className="font-mono text-row">{match}</Text>
                  <Text className="text-label text-muted-foreground"> → </Text>
                  {ruleOwnerLabel(rule, view.roles)}
                </Text>
              </View>
            );
          })}
        </View>
      )}
      <Text className="px-4 py-2 text-row text-muted-foreground">
        A new crash or error ticket goes to the last matching rule, then CODEOWNERS, then the owner. Change it in the web app, under the stack&apos;s settings.
      </Text>
    </View>
  );
};

const ownerLabel = (view: OwnershipView) => view.owner || (view.owner_role ? roleRotaLabel(view.roles, view.owner_role) : "");

const OwnershipFacts = ({ view }: { view: OwnershipView }) => (
  <>
    <FactRow label="Owner">
      <Text className={cn("shrink text-right text-label", !ownerLabel(view) && "text-muted-foreground")}>{ownerLabel(view) || "Nobody"}</Text>
    </FactRow>
    <FactRow label="CODEOWNERS">
      <Dot className={view.codeowners ? "bg-success" : "bg-muted-foreground"} />
      <Text className="text-label">{view.codeowners ? "On" : "Off"}</Text>
    </FactRow>
    {view.codeowners_file && <CodeOwnersSummary file={view.codeowners_file} />}
  </>
);

// The file's state in a line, then every owner in it that maps to nobody here; mapped ones need no attention.
const CodeOwnersSummary = ({ file }: { file: CodeOwnersFile }) => {
  const where = codeOwnersWhere(file);
  return (
    <View className="gap-1.5 px-4 py-2">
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
            <Text key={owner} selectable className="font-mono text-row">
              {owner}
            </Text>
          ))}
          <Text className="text-row text-muted-foreground">A GitHub user maps once they link that account to sign in here.</Text>
        </View>
      )}
    </View>
  );
};
