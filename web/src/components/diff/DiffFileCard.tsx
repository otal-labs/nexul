import { ChevronRightIcon } from "lucide-react";
import { Fragment, memo, useMemo, useState } from "react";

import { lineKey, patchRows, rowLine, showHidden } from "@nexul/client-core/patch";

import { DiffRow } from "@/components/diff/DiffRow";
import { LineComment } from "@/components/diff/LineComment";
import { LineCommentComposer } from "@/components/diff/LineCommentComposer";
import { lineDraftKey, type LineAt } from "@/hooks/LineDraftHooks";
import { cn } from "@/lib/utils";
import type { Message } from "@/models/Chat";
import type { DiffFile } from "@/models/Diff";
import type { PRLink } from "@/models/Ticket";

interface DiffFileCardProps {
  pr: PRLink;
  file: DiffFile;
  /** The file's comments made on the commit shown, each on one of its rows. */
  comments: Message[];
  startsOpen: boolean;
  /** The commit shown; a composer belongs to the lines of the one it was opened on. */
  head: string;
  /** The lines of this file that hold a comment not posted yet. */
  drafted: string[];
  canComment: boolean;
  onComment: (body: string, line: LineAt) => Promise<unknown>;
}

const NONE: string[] = [];

const emptyText = (file: DiffFile) => (file.cut ? "Not shown here. Open the pull request to read it." : "No text changes to show.");

export const DiffFileCard = memo(({ pr, file, comments, startsOpen, head, drafted, canComment, onComment }: DiffFileCardProps) => {
  const [open, setOpen] = useState(startsOpen || drafted.length > 0);
  const [composers, setComposers] = useState({ head, lines: NONE });
  const opened = composers.head === head ? composers.lines : NONE;
  const writing = canComment ? [...new Set([...drafted, ...opened])] : NONE;
  // Folded with a composer open, the rows stay mounted out of sight, so its text is there when the file is opened again.
  const mounted = open || writing.length > 0;
  const rows = useMemo(() => (mounted ? patchRows(file.patch) : []), [mounted, file.patch]);
  const byLine = useMemo(() => {
    const lines = new Map<string, Message[]>();
    for (const c of comments) {
      if (!c.diff_line) continue;
      const key = lineKey(c.diff_line.side, c.diff_line.line);
      lines.set(key, [...(lines.get(key) ?? []), c]);
    }
    return lines;
  }, [comments]);
  const write = (key: string) => setComposers({ head, lines: opened.includes(key) ? opened : [...opened, key] });
  const close = (key: string) => setComposers({ head, lines: opened.filter((k) => k !== key) });
  const renamed = file.previous_path && file.previous_path !== file.path;

  return (
    <section className="overflow-hidden rounded-lg border bg-card" aria-label={showHidden(file.path)}>
      <button
        type="button"
        aria-expanded={open}
        className="flex min-h-10 w-full items-center gap-2 px-3 py-2 text-left text-xs hover:bg-accent pointer-coarse:min-h-11"
        onClick={() => setOpen(!open)}
      >
        <ChevronRightIcon aria-hidden className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform duration-150 ease-standard", open && "rotate-90")} />
        <span className="min-w-0 flex-1 font-mono break-all">
          {renamed && <span className="text-muted-foreground">{showHidden(file.previous_path ?? "")} → </span>}
          {showHidden(file.path)}
        </span>
        {comments.length > 0 && <span className="shrink-0 text-muted-foreground">{comments.length === 1 ? "1 comment" : `${comments.length} comments`}</span>}
        <span className="shrink-0 font-mono tabular-nums">
          <span className="text-success">+{file.additions}</span> <span className="text-destructive">-{file.deletions}</span>
        </span>
      </button>
      {open && rows.length === 0 && <p className="border-t px-3 py-2 text-xs text-muted-foreground">{emptyText(file)}</p>}
      {rows.length > 0 && (
        <div hidden={!open} className="grid grid-cols-[auto_auto_1.25rem_minmax(0,1fr)] border-t font-mono text-xs leading-5 [font-variant-ligatures:none]">
          {rows.map((row, i) => {
            const at = rowLine(row);
            const key = at && lineKey(at.side, at.line);
            const here = (key && byLine.get(key)) || [];
            return (
              <Fragment key={i}>
                <DiffRow row={row} onComment={canComment && key ? () => write(key) : undefined} />
                {(here.length > 0 || (key !== undefined && writing.includes(key))) && (
                  <div className="col-span-full space-y-2 border-y bg-surface-2 p-3 font-sans">
                    {here.length > 0 && (
                      <ul className="space-y-2">
                        {here.map((c) => (
                          <LineComment key={c.id} message={c} />
                        ))}
                      </ul>
                    )}
                    {at && key && writing.includes(key) && (
                      <LineCommentComposer
                        draftKey={lineDraftKey(pr, { path: file.path, ...at })}
                        at={{ path: file.path, ...at }}
                        head={head}
                        fresh={opened.includes(key)}
                        onSubmit={(body) => onComment(body, { path: file.path, ...at })}
                        onFocus={() => write(key)}
                        onClose={() => close(key)}
                      />
                    )}
                  </div>
                )}
              </Fragment>
            );
          })}
        </div>
      )}
      {open && rows.length > 0 && file.cut && <p className="border-t px-3 py-2 text-xs text-muted-foreground">The rest of this file is too large to show here.</p>}
    </section>
  );
});
