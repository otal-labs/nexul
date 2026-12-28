import { showHidden, type DiffLineRef } from "@nexul/client-core/patch";

// Names a line the diff below doesn't show, and the commit when it isn't the one shown.
export const LinePlace = ({ at, head }: { at: Pick<DiffLineRef, "path" | "line" | "commit">; head: string }) => (
  <>
    <span className="font-mono break-all">
      {showHidden(at.path)}:{at.line}
    </span>
    {!head.startsWith(at.commit) && (
      <>
        , on older commit <span className="font-mono">{at.commit.slice(0, 7)}</span>
      </>
    )}
  </>
);
