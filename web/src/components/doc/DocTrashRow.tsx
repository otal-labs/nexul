import { ArchiveRestoreIcon, Trash2Icon } from "lucide-react";
import { personLabel } from "@nexul/client-core/person";

import { ActionButton } from "@/components/action/ActionButton";
import { formatShortAgo } from "@/components/doc/docTime";
import { usePerson } from "@/hooks/PeopleHooks";
import { usePurgeDoc, useRestoreDocFromTrash } from "@/hooks/DocTrashHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { TrashedDoc } from "@/models/Doc";
import { formatDateParts } from "@/utils/TimeUtility";

interface DocTrashRowProps {
  doc: TrashedDoc;
}

// One deleted doc: who deleted it and when, the day the sweep deletes it for good, and both ways out.
export const DocTrashRow = ({ doc }: DocTrashRowProps) => {
  const deleter = personLabel(usePerson(doc.deleted_by));
  const restore = useRestoreDocFromTrash();
  const purge = usePurgeDoc();
  const { open: confirm } = useConfirmationDialog();
  const purgeOn = formatDateParts(new Date(doc.purge_at), { month: "short", day: "numeric", year: "numeric" });

  const deleteForGood = async () => {
    const ok = await confirm({
      title: "Delete for good?",
      message: `"${doc.title}", its versions, thread and attachments are deleted for good. This can't be undone.`,
      confirmLabel: "Delete for good",
      destructive: true,
    });
    if (ok) purge.mutate(doc.id);
  };

  return (
    <li className="flex items-center gap-2 px-5 py-2.5 transition-colors duration-150 ease-standard hover:bg-accent">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm" title={doc.title}>
          {doc.title}
        </p>
        <p className="truncate text-xs text-muted-foreground">
          {`Deleted by ${deleter} · `}
          <span className="font-mono tabular-nums">{formatShortAgo(doc.deleted_at)}</span>
          {" · deleted for good on "}
          <time className="font-mono tabular-nums" dateTime={doc.purge_at}>
            {purgeOn}
          </time>
        </p>
      </div>
      <ActionButton permission="docs:delete" projectId={doc.project_id} verb="restore docs" variant="ghost" size="sm" icon={ArchiveRestoreIcon} loading={restore.isPending} onClick={() => restore.mutate(doc.id)}>
        Restore
      </ActionButton>
      <ActionButton
        permission="docs:delete"
        projectId={doc.project_id}
        verb="delete docs for good"
        variant="ghost"
        size="icon"
        className="size-8"
        liveClassName="text-destructive"
        icon={Trash2Icon}
        aria-label={`Delete "${doc.title}" for good`}
        title="Delete for good"
        loading={purge.isPending}
        onClick={() => void deleteForGood()}
      />
    </li>
  );
};
