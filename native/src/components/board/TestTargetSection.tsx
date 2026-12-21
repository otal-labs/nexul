import ExternalLink from "lucide-react-native/icons/external-link";
import { Linking, Pressable, View } from "react-native";

import { targetRunsLine } from "@nexul/client-core/ticketEvidence";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useFetchTestTarget } from "@/hooks/TicketTestHooks";

// Where a ticket in a testing column is tested and the commit its deploy runs, above the Evidence that names the deploy
// each result was made on; Pass and Fail stay on the web.
export const TestTargetSection = ({ ticketId }: { ticketId: string }) => {
  const { data: target, error, isPending } = useFetchTestTarget(ticketId);
  return (
    <View className="gap-2">
      <Microheader className="px-1">Where to test</Microheader>
      {isPending && <LoadingDisplay message="Finding a test environment" />}
      {error && <ErrorDisplay error={error} className="px-0" />}
      {target?.url === "" && (
        <Text role="status" className="px-1 text-row text-muted-foreground">
          No test environment yet. Testing never uses production, so add a branch deploy rule with its own network in the web app.
        </Text>
      )}
      {target && target.url !== "" && (
        <View className="gap-1 rounded-xl border border-border bg-card px-4 py-2">
          <Pressable
            role="link"
            aria-label={`Open ${target.url}`}
            onPress={() => void Linking.openURL(target.url)}
            className="min-h-11 flex-row items-center gap-2 rounded-md active:bg-accent"
          >
            <Icon as={ExternalLink} size={14} className="text-muted-foreground" />
            <Text className="shrink font-mono text-sm">{target.url}</Text>
          </Pressable>
          {target.kind === "shared" && <Text className="text-xs text-muted-foreground">Shared, may include other changes.</Text>}
          {target.kind === "preview" && target.branch && (
            <Text className="text-xs text-muted-foreground">
              Preview of <Text className="font-mono text-xs text-muted-foreground">{target.branch}</Text>
            </Text>
          )}
          <Text className="pb-1 font-mono text-xs text-muted-foreground">{targetRunsLine(target)}</Text>
        </View>
      )}
    </View>
  );
};
