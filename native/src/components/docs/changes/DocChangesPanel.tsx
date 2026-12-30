import { View } from "react-native";

import { waitLine } from "@nexul/client-core/docChanges";

import { DocChangeCard } from "@/components/docs/changes/DocChangeCard";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Skeleton } from "@/components/Skeleton";
import { Text } from "@/components/ui/text";
import { useFetchDocChangeRequests } from "@/hooks/DocChangeHooks";
import type { Doc } from "@/models/Doc";

// The Changes side, in the body's place: each open change request against the live text, oldest first, for someone who may accept it.
export const DocChangesPanel = ({ doc }: { doc: Doc }) => {
  const { data, error, isPending } = useFetchDocChangeRequests(doc.id);
  return (
    <View className="gap-3.5 px-4">
      {isPending && <Skeleton message="Loading the changes" rows={4} mark={0} className="px-1" />}
      {error && <ErrorDisplay error={error} className="px-1" />}
      {data && (
        <Text className="px-1 text-label text-muted-foreground">
          {waitLine(data.open)} for review. Accepting one saves it as a new version, which History on the web can restore.
        </Text>
      )}
      {data && !data.can_decide && <EmptyRow message="Someone who can edit this doc reviews them here." />}
      {data?.items.map((change) => (
        <DocChangeCard key={change.id} docId={doc.id} projectId={doc.project_id} change={change} current={data.current ?? ""} />
      ))}
    </View>
  );
};
