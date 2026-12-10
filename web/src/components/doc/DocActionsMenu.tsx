import { ArchiveIcon, ArchiveRestoreIcon, Ellipsis, FlagIcon, HistoryIcon, Link2Icon, LockIcon, LockOpenIcon, ShieldIcon, TicketPlusIcon } from "lucide-react";
import { useState } from "react";

import { DocHistoryDialog } from "@/components/doc/DocHistoryDialog";
import { DocMoveToFolderItem } from "@/components/doc/DocMoveToFolderItem";
import { DocShareDialog } from "@/components/doc/DocShareDialog";
import { ActionMenuItem } from "@/components/action/ActionMenuItem";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useSetDocLocked } from "@/hooks/DocHooks";
import { useDocFeedbackDialog } from "@/hooks/useDocFeedbackDialog";
import { useEntityActions } from "@/hooks/useEntityActions";
import type { Doc } from "@/models/Doc";

interface DocActionsMenuProps {
  doc: Doc;
  onCreateTicket: () => void;
  onPermissions: () => void;
  onArchive: () => void;
  onRestore: () => void;
}

export const DocActionsMenu = ({ doc, onCreateTicket, onPermissions, onArchive, onRestore }: DocActionsMenuProps) => {
  const answer = useEntityActions("doc", doc.id);
  const setLocked = useSetDocLocked();
  const reportProblem = useDocFeedbackDialog();
  const [historyOpen, setHistoryOpen] = useState(false);
  const [shareOpen, setShareOpen] = useState(false);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon" className="size-7" aria-label="Doc actions">
          <Ellipsis className="size-4" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-60 p-1">
        <ActionMenuItem permission="tickets:write" projectId={doc.project_id} verb="create tickets" icon={TicketPlusIcon} onSelect={onCreateTicket}>
          Create ticket from this doc
        </ActionMenuItem>
        <ActionMenuItem permission="tickets:write" projectId={doc.project_id} verb="report problems" icon={FlagIcon} onSelect={() => void reportProblem(doc.id)}>
          Report a problem
        </ActionMenuItem>
        <ActionMenuItem permission="docs:read" answer={answer("docs:read")} verb="read this doc's history" icon={HistoryIcon} onSelect={() => setHistoryOpen(true)}>
          History
        </ActionMenuItem>
        <ActionMenuItem permission="docs:read" answer={answer("docs:read")} verb="see this doc's share links" icon={Link2Icon} onSelect={() => setShareOpen(true)}>
          Share link…
        </ActionMenuItem>
        <ActionMenuItem permission="permissions:write" answer={answer("permissions:write")} verb="manage this doc's permissions" icon={ShieldIcon} onSelect={onPermissions}>
          Permissions…
        </ActionMenuItem>
        {!doc.locked && (
          <ActionMenuItem permission="docs:lock" answer={answer("docs:lock")} verb="lock docs" icon={LockIcon} onSelect={() => setLocked.mutate({ id: doc.id, locked: true })}>
            Lock
          </ActionMenuItem>
        )}
        {doc.locked && (
          <ActionMenuItem permission="docs:lock" answer={answer("docs:lock")} verb="unlock docs" icon={LockOpenIcon} onSelect={() => setLocked.mutate({ id: doc.id, locked: false })}>
            Unlock
          </ActionMenuItem>
        )}
        <DocMoveToFolderItem doc={doc} />
        {!doc.archived && (
          <ActionMenuItem permission="docs:write" answer={answer("docs:write")} verb="archive docs" icon={ArchiveIcon} onSelect={onArchive}>
            Archive
          </ActionMenuItem>
        )}
        {doc.archived && (
          <ActionMenuItem permission="docs:write" answer={answer("docs:write")} verb="restore docs" icon={ArchiveRestoreIcon} onSelect={onRestore}>
            Restore
          </ActionMenuItem>
        )}
      </PopoverContent>
      {historyOpen && <DocHistoryDialog doc={doc} onClose={() => setHistoryOpen(false)} />}
      {shareOpen && <DocShareDialog doc={doc} onClose={() => setShareOpen(false)} />}
    </Popover>
  );
};
