import { Trash2Icon } from "lucide-react";
import type { RefObject } from "react";

import { DocTrashRow } from "@/components/doc/DocTrashRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";

interface DocTrashDialogProps {
  projectId: string;
  open: boolean;
  onClose: () => void;
  /** Where focus lands on close; it has no trigger of its own, since a menu, a toast or the list opens it. */
  returnFocus: RefObject<HTMLButtonElement | null>;
}

// The project's deleted docs the viewer may delete, newest first; always mounted, so closing hands focus back to its opener.
export const DocTrashDialog = ({ projectId, open, onClose, returnFocus }: DocTrashDialogProps) => {
  const { data, error, isPending } = useFetchDocTrash(projectId, open);
  const items = data?.items;
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        className="gap-0 p-0 sm:max-w-[36rem]"
        onCloseAutoFocus={(event) => {
          if (!returnFocus.current) return;
          event.preventDefault();
          returnFocus.current.focus();
        }}
      >
        <DialogHeader className="border-b border-border px-5 py-4">
          <DialogTitle>Trash</DialogTitle>
          <DialogDescription>Deleted docs wait here for 30 days, whole, then are deleted for good.</DialogDescription>
        </DialogHeader>
        {isPending && <LoadingDisplay className="py-10" />}
        {error && <ErrorDisplay error={error} title="Couldn't load the trash." className="m-5" />}
        {items && items.length === 0 && <NoDataDisplay icon={Trash2Icon} message="The trash is empty" className="border-0 py-10" />}
        {items && items.length > 0 && (
          <ul aria-label="Deleted docs" className="min-h-0 overflow-y-auto py-1">
            {items.map((doc) => (
              <DocTrashRow key={doc.id} doc={doc} />
            ))}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  );
};
