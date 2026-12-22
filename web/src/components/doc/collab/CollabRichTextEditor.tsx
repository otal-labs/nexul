import type { ComponentProps } from "react";

import { ConflictBanner } from "@/components/doc/collab/ConflictBanner";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

interface CollabRichTextEditorProps
  extends Pick<ComponentProps<typeof RichTextEditor>, "value" | "onChange" | "onHeadingsChange" | "aria-label" | "attachTo" | "pageAuthor" | "holdOutsideImages"> {
  session: CollabSession;
}

// The editor mounts empty and fills a frame or two later; the static body's height is held meanwhile, so what sits under
// it doesn't jump up and back.
const HOLD_MS = 500;
const holdHeight = (shown: HTMLElement | null) => {
  if (!shown) return;
  return () => {
    const frame = shown.parentElement;
    if (!frame) return;
    frame.style.minHeight = `${shown.offsetHeight}px`;
    setTimeout(() => (frame.style.minHeight = ""), HOLD_MS);
  };
};

// A body joined to its live room, read-only until its replay lands so typing into the empty doc never merges over it.
export const CollabRichTextEditor = ({ session, ...editor }: CollabRichTextEditorProps) => (
  <div>
    {!session.synced && (
      <div ref={holdHeight}>
        <DocBodyView body={editor.value} pageAuthor={editor.pageAuthor} holdOutsideImages={editor.holdOutsideImages} />
      </div>
    )}
    {session.synced && (
      <RichTextEditor
        key={session.key}
        {...editor}
        collab={{ doc: session.doc, provider: session.provider, user: session.user, seed: session.seed }}
      />
    )}
    {session.applyError && (
      <ConflictBanner
        onKeepMine={() => {
          session.dismissApplyError();
          session.provider.recoverKeepMine();
        }}
        onTakeServer={() => {
          session.dismissApplyError();
          session.resetSession();
        }}
      />
    )}
  </div>
);
