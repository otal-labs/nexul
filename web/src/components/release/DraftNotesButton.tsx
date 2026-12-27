import { useState } from "react";

import { NotebookPenIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { PlayButton } from "@/components/play/PlayButton";
import { PlayRunDialog } from "@/components/play/PlayRunDialog";
import { useRunBlockedReason } from "@/hooks/PairingProjectHooks";
import { useListReleaseIntoDoc } from "@/hooks/ReleaseHooks";
import type { ListedPlay } from "@/models/Play";
import type { Release } from "@/models/Release";

interface DraftNotesButtonProps {
  release: Release;
  play: ListedPlay;
  // The notes were drafted before.
  again: boolean;
}

// Runs the notes play on the release's doc, listing the release into one first when it has none; while it runs, the button opens the run.
export const DraftNotesButton = ({ release, play, again }: DraftNotesButtonProps) => {
  const listIntoDoc = useListReleaseIntoDoc();
  const [newDocId, setNewDocId] = useState("");
  const blocked = useRunBlockedReason(release.project_id, play);

  return (
    <>
      {release.notes_doc_id && (
        <PlayButton play={play} projectId={release.project_id} targetType="doc" targetId={release.notes_doc_id} label={again ? "Draft again" : "Draft notes"} />
      )}
      {!release.notes_doc_id && (
        <ActionButton
          permission="tickets:write"
          projectId={release.project_id}
          verb="draft a release's notes"
          variant="outline"
          size="sm"
          icon={NotebookPenIcon}
          blocked={blocked || undefined}
          disabled={blocked === undefined}
          loading={listIntoDoc.isPending}
          onClick={() => listIntoDoc.mutate(release.id, { onSuccess: (listed) => setNewDocId(listed.notes_doc_id) })}
        >
          Draft notes
        </ActionButton>
      )}
      <PlayRunDialog play={play} projectId={release.project_id} targetType="doc" targetId={newDocId} open={newDocId !== ""} onClose={() => setNewDocId("")} />
    </>
  );
};
