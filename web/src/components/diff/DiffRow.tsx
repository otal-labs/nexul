import { showHidden, type PatchRow, type PatchRowKind } from "@nexul/client-core/patch";

import { cn } from "@/lib/utils";

const rowTint: Record<PatchRowKind, string> = {
  hunk: "bg-surface-2 text-muted-foreground",
  note: "text-muted-foreground italic",
  context: "",
  add: "bg-success/10 dark:bg-success/16",
  remove: "bg-destructive/10 dark:bg-destructive/16",
};
const signs: Record<PatchRowKind, string> = { hunk: "", note: "", context: "", add: "+", remove: "-" };
const numberClass = "px-2 text-right text-muted-foreground tabular-nums select-none";

interface DiffRowProps {
  row: PatchRow;
  /** Left out for a viewer who may not post, and for a row with no line. */
  onComment?: (() => void) | undefined;
}

// The two numbers are the button that comments on the line. The code is only ever a text node: it is a stranger's.
export const DiffRow = ({ row, onComment }: DiffRowProps) => {
  const numbers = (
    <>
      <span className={numberClass}>{row.oldNo}</span>
      <span className={numberClass}>{row.newNo}</span>
    </>
  );
  return (
    <div className={cn("col-span-full grid grid-cols-subgrid", rowTint[row.kind])}>
      {onComment && (
        <button
          type="button"
          aria-label={`Comment on line ${row.newNo ?? row.oldNo}${row.newNo === undefined ? ", removed" : ""}`}
          className="quiet-focus col-span-2 grid cursor-pointer grid-cols-subgrid outline-none hover:bg-brand-tint focus-visible:bg-brand-tint pointer-coarse:min-h-11"
          onClick={onComment}
        >
          {numbers}
        </button>
      )}
      {!onComment && numbers}
      <span aria-hidden className={cn("text-center select-none", row.kind === "add" && "text-success", row.kind === "remove" && "text-destructive")}>
        {signs[row.kind]}
      </span>
      <code className="min-h-[1lh] pr-3 break-words whitespace-pre-wrap">{showHidden(row.text)}</code>
    </div>
  );
};
