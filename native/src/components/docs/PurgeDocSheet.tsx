import { useLocalSearchParams, useRouter } from "expo-router";

import { ConfirmSheet } from "@/components/ConfirmSheet";
import { useFetchDocTrash, usePurgeDoc } from "@/hooks/DocTrashHooks";

// Asks before a doc in the trash is deleted for good, since nothing brings it back.
export const PurgeDocSheet = () => {
  const router = useRouter();
  const { docId, projectId } = useLocalSearchParams<{ docId: string; projectId: string }>();
  const { data } = useFetchDocTrash(projectId);
  const doc = data?.items.find((d) => d.id === docId);
  const purge = usePurgeDoc();
  return (
    <ConfirmSheet
      title={doc ? `Delete "${doc.title}" for good?` : "Delete this doc for good?"}
      message="Its versions, thread and attachments are deleted with it. This can't be undone."
      mutation={purge}
      permission="docs:delete"
      projectId={projectId}
      verb="delete docs for good"
      name="Delete for good"
      busyLabel="Deleting…"
      cancelLabel="Keep in the trash"
      variant="destructive"
      onPress={() => purge.mutate(docId, { onSuccess: () => router.back() })}
    />
  );
};
