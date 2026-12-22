import { useNavigate } from "react-router";

import { useDeleteRelease, useFetchReleaseTickets } from "@/hooks/ReleaseHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Release } from "@/models/Release";

const heldLine = (count: number | undefined): string => {
  if (count === 0) return "No tickets are in it. ";
  if (count === 1) return "The 1 ticket in it stays as it is. ";
  return `The ${count ?? ""} tickets in it stay as they are. `.replace("  ", " ");
};

// Asks first, saying how many tickets the reader sees in it, then deletes the release and returns to the project's list.
export const useConfirmDeleteRelease = (release: Release) => {
  const { data: tickets } = useFetchReleaseTickets(release.id);
  const { open: confirm } = useConfirmationDialog();
  const deleteRelease = useDeleteRelease();
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();

  return async () => {
    const ok = await confirm({
      title: `Delete ${release.name}?`,
      message: `${heldLine(tickets?.total)}${release.notes_doc_id ? "Its doc stays too. " : ""}This can't be undone; Archive only hides it.`,
      confirmLabel: "Delete release",
    });
    if (!ok) return;
    deleteRelease.mutate(release, { onSuccess: () => void navigate(wsPath("/releases")) });
  };
};
