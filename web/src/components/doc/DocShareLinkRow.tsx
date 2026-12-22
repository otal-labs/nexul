import type { DocShareLink } from "@nexul/client-core/docSharing";

import { ActionButton } from "@/components/action/ActionButton";
import { useRevokeDocShareLink } from "@/hooks/DocShareLinkHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import type { Doc } from "@/models/Doc";
import { formatDay, formatShortDate } from "@/utils/TimeUtility";

interface DocShareLinkRowProps {
  doc: Doc;
  link: DocShareLink;
}

// One live link: who made it and when, when it stops working, the last day it was opened, and revoke.
export const DocShareLinkRow = ({ doc, link }: DocShareLinkRowProps) => {
  const nameOf = usePersonNamer();
  const revoke = useRevokeDocShareLink(doc.id);
  const { open: confirm } = useConfirmationDialog();
  const opened = link.last_used_on ? `last opened ${formatDay(link.last_used_on)}` : "not opened yet";
  const onRevoke = async () => {
    if (await confirm({ title: "Revoke this link?", message: "Anyone holding it gets a missing page from now on.", confirmLabel: "Revoke link" })) revoke.mutate(link.id);
  };
  return (
    <li className="flex items-center gap-3 px-3 py-2">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm">
          Made by {nameOf(link.created_by)} on {formatShortDate(link.created_at)}
        </p>
        <p className="truncate text-xs text-muted-foreground">
          Expires {formatShortDate(link.expires_at)} · {opened}
        </p>
      </div>
      <ActionButton permission="docs:publish" projectId={doc.project_id} verb="revoke share links" type="button" variant="ghost" size="sm" liveClassName="hover:text-destructive" loading={revoke.isPending} onClick={() => void onRevoke()}>
        Revoke
      </ActionButton>
    </li>
  );
};
