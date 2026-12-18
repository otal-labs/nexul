import { useLocalSearchParams, useRouter } from "expo-router";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { SheetBody } from "@/components/SheetBody";
import { SheetTitle } from "@/components/SheetTitle";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { useFetchDocTrash, usePurgeDoc } from "@/hooks/DocTrashHooks";

// Asks before a doc in the trash is deleted for good, since nothing brings it back.
export const PurgeDocSheet = () => {
  const router = useRouter();
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const { data } = useFetchDocTrash(projectId);
  const doc = data?.items.find((d) => d.id === docId);
  const purge = usePurgeDoc();
  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={doc ? `Delete "${doc.title}" for good?` : "Delete this doc for good?"} className="px-0 pb-0" />
      <Text className="text-body leading-[22px] text-muted-foreground">Its versions, thread and attachments are deleted with it. This can&apos;t be undone.</Text>
      {purge.error && <ErrorDisplay error={purge.error} className="px-0" />}
      <ActionButton
        permission="docs:delete"
        projectId={projectId}
        verb="delete docs for good"
        name="Delete for good"
        variant="destructive"
        aria-busy={purge.isPending}
        onPress={() => purge.mutate(docId, { onSuccess: () => router.back() })}
      >
        <Text>{purge.isPending ? "Deleting…" : "Delete for good"}</Text>
      </ActionButton>
      <Button variant="outline" disabled={purge.isPending} onPress={() => router.back()}>
        <Text>Keep in the trash</Text>
      </Button>
    </SheetBody>
  );
};
