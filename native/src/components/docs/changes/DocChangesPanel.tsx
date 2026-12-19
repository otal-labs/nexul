import { View } from "react-native";

import { DocChangeCard } from "@/components/docs/changes/DocChangeCard";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Text } from "@/components/ui/text";
import { useFetchDocChangeRequests } from "@/hooks/DocChangeHooks";
import type { Doc } from "@/models/Doc";

const waitLine = (n: number) => (n === 1 ? "1 change waits" : `${n} changes wait`);

// The Changes side, in the body's place: each open change request against the live text, oldest first, for someone who may accept it.
export const DocChangesPanel = ({ doc }: { doc: Doc }) => {
  const { data, error, isPending } = useFetchDocChangeRequests(doc.id);
  return (
    <View className="gap-3 px-5">
      {isPending && <LoadingDisplay message="Loading the changes" />}
      {error && <ErrorDisplay error={error} />}
      {data && (
        <View className="gap-1">
          <Text role="heading" className="text-lg font-semibold leading-snug tracking-tight">
            Changes
          </Text>
          <Text className="text-row text-muted-foreground">
            {waitLine(data.open)} for review. Accepting one saves it as a new version, which History on the web can restore.
          </Text>
        </View>
      )}
      {data && !data.can_decide && <EmptyRow message="Someone who can edit this doc reviews them here." />}
      {data?.items.map((change) => (
        <DocChangeCard key={change.id} docId={doc.id} projectId={doc.project_id} change={change} current={data.current ?? ""} />
      ))}
    </View>
  );
};
