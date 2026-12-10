import { useMutation, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense } from "react";
import { toast } from "sonner";

import { errorMessage } from "@/api/client";
import { uploadDrawing, type DrawingExport, type DrawingImage } from "@/components/doc/drawing/drawing";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { getAttachmentsKey, useAttachmentText } from "@/hooks/AttachmentHooks";
import { attachmentPath, type AttachmentOwner } from "@/models/Attachment";

// Lazy: the whiteboard library downloads only when someone opens a drawing to edit it.
const DrawingCanvas = lazy(() => import("@/components/doc/drawing/DrawingCanvas").then((m) => ({ default: m.DrawingCanvas })));

export interface DrawingDialogProps {
  owner: AttachmentOwner;
  /** The scene attachment of the drawing being edited, already checked to be the owner's; null starts an empty one. */
  sceneId: string | null;
  onClose: () => void;
  onSaved: (image: DrawingImage) => void;
}

// Escape and outside clicks belong to the whiteboard here; closing means Cancel, so a stray key never drops a drawing.
const keepOpen = (event: Event) => event.preventDefault();

export const DrawingDialog = ({ owner, sceneId, onClose, onSaved }: DrawingDialogProps) => {
  const client = useQueryClient();
  const scene = useAttachmentText(sceneId ? attachmentPath(sceneId) : null);
  const save = useMutation({
    mutationFn: (drawing: DrawingExport) => uploadDrawing(owner, drawing),
    onSuccess: async (image) => {
      // The new files must be in the owner's list before Edit drawing shows on them.
      await client.invalidateQueries({ queryKey: [getAttachmentsKey] });
      onSaved(image);
      onClose();
    },
    onError: (error) => toast.error(errorMessage(error)),
  });
  const ready = !sceneId || scene.data !== undefined;
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        aria-describedby={undefined}
        onEscapeKeyDown={keepOpen}
        onInteractOutside={keepOpen}
        className="flex h-[min(52rem,calc(100dvh-4rem))] overflow-hidden flex-col gap-3 p-3 sm:max-w-[min(80rem,calc(100%-2rem))]"
      >
        <DialogHeader>
          <DialogTitle className="text-sm font-medium">Drawing</DialogTitle>
        </DialogHeader>
        {sceneId && scene.isPending && <LoadingDisplay label="Opening drawing" />}
        {scene.error && (
          <p role="alert" className="text-xs text-destructive">
            Can't open this drawing: {errorMessage(scene.error)}
          </p>
        )}
        {ready && (
          <Suspense fallback={<LoadingDisplay label="Loading whiteboard" />}>
            <DrawingCanvas scene={scene.data ?? null} saving={save.isPending} onSave={save.mutate} onCancel={onClose} />
          </Suspense>
        )}
      </DialogContent>
    </Dialog>
  );
};
