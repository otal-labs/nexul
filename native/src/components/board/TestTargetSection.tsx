import { Linking, View } from "react-native";

import { TestTargetKind, noTestTargetLine, targetRunsLine, type TestTarget } from "@nexul/client-core/ticketEvidence";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Skeleton } from "@/components/Skeleton";
import { ExternalLink, FlaskConical } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useFetchTestTarget } from "@/hooks/TicketTestHooks";

const targetNote = (target: TestTarget) => {
  if (target.kind === TestTargetKind.Shared) return "Shared, may include other changes.";
  return target.kind === TestTargetKind.Preview && target.branch ? `Preview of ${target.branch}` : "";
};

// Where a ticket in a testing column is tested and the commit its deploy runs, above the Evidence that names the deploy
// each result was made on; Pass and Fail stay on the web.
export const TestTargetSection = ({ ticketId }: { ticketId: string }) => {
  const { data: target, error, isPending } = useFetchTestTarget(ticketId);
  const note = target && targetNote(target);
  if (target?.url === "") {
    return (
      <View className="gap-1 px-2.5 pb-1">
        <Text role="heading" className="text-label font-medium text-muted-foreground">
          Where to test
        </Text>
        <Text role="status" className="text-row text-muted-foreground">
          {noTestTargetLine} in the web app.
        </Text>
      </View>
    );
  }
  return (
    <Well title="Where to test">
      {isPending && <Skeleton message="Finding a test environment" rows={1} className="px-4" />}
      {error && <ErrorDisplay error={error} className="px-4 pb-3" />}
      {target && (
        <Row
          inset
          role="link"
          aria-label={`Open ${target.url}, ${targetRunsLine(target)}`}
          leading={<Icon as={FlaskConical} className="size-5 text-soft-foreground" />}
          title={target.url}
          sub={
            <>
              <Text className="text-row text-muted-foreground">{targetRunsLine(target)}</Text>
              {!!note && <Text className="text-row text-muted-foreground">{note}</Text>}
            </>
          }
          trailing={<Icon as={ExternalLink} className="size-4 text-faint" />}
          onPress={() => void Linking.openURL(target.url)}
        />
      )}
    </Well>
  );
};
