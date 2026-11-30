import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";

// What a row unfolds into: one panel on `surface-2` indented to the auto plays' column, its fields as label rows,
// inside a container so they stack in a narrow pane.
export const UnfoldedEditor = ({ label, children }: { label: string; children: ReactNode }) => (
  <div className="settle-in py-3 pr-3 pl-4 sm:pl-12">
    <div role="group" aria-label={label} className="@container rounded-lg bg-surface-2 px-4 ring-1 ring-border sm:px-6">
      <div>{children}</div>
    </div>
  </div>
);

interface EditorFooterProps {
  // The row's own ghost actions at the left (Delete, History).
  children?: ReactNode;
  dirty: boolean;
  // What Discard changes? says is lost.
  discard: string;
  onClose: () => void;
  cancelLabel?: string;
  saving: boolean;
  // Absent for a reader: no Save.
  onSave?: (() => void) | undefined;
}

// Save and Cancel at an unfolded row's foot; it stays at the bottom of the screen while the panel is taller than it,
// on the panel's opaque fill under a hairline.
export const EditorFooter = ({ children, dirty, discard, onClose, cancelLabel = "Cancel", saving, onSave }: EditorFooterProps) => {
  const { open: confirm } = useConfirmationDialog();
  const back = async () => {
    if (!dirty || (await confirm({ title: "Discard changes?", message: discard, confirmLabel: "Discard changes" }))) onClose();
  };

  return (
    <div className="sticky -bottom-px z-10 -mx-4 flex h-14 items-center gap-2 rounded-b-lg border-t border-border bg-surface-2 px-4 sm:-mx-6 sm:px-6">
      <span aria-hidden className="pointer-events-none absolute inset-x-0 -top-6 h-6 bg-linear-to-t from-surface-2 to-transparent" />
      {children}
      <span className="flex-1" />
      <Button type="button" variant="outline" onClick={() => void back()}>
        {cancelLabel}
      </Button>
      {onSave && (
        <Button type="button" loading={saving} onClick={onSave}>
          Save
        </Button>
      )}
    </div>
  );
};
