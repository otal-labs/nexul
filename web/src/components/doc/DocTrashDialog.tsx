import { Trash2Icon } from "lucide-react";

import { DocTrashRow } from "@/components/doc/DocTrashRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useFetchDocTrash } from "@/hooks/DocTrashHooks";

interface DocTrashDialogProps {
  projectId: string;
  onClose: () => void;
}

// The project's deleted docs the viewer may delete, newest first; mounted while open, so each open reads them again.
export const DocTrashDialog = ({ projectId, onClose }: DocTrashDialogProps) => {
  const { data, error, isPending } = useFetchDocTrash(projectId);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="gap-0 p-0 sm:max-w-[36rem]">
        <DialogHeader className="border-b border-border px-5 py-4">
          <DialogTitle>Trash</DialogTitle>
          <DialogDescription>Deleted docs wait here for 30 days, whole, then are deleted for good.</DialogDescription>
        </DialogHeader>
        {isPending && <LoadingDisplay className="py-10" />}
        {error && <ErrorDisplay error={error} title="Couldn't load the trash." className="m-5" />}
        {data && data.items.length === 0 && <NoDataDisplay icon={Trash2Icon} message="The trash is empty" className="border-0 py-10" />}
        {data && data.items.length > 0 && (
          <ul aria-label="Deleted docs" className="min-h-0 overflow-y-auto py-1">
            {data.items.map((doc) => (
              <DocTrashRow key={doc.id} doc={doc} />
            ))}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  );
};
