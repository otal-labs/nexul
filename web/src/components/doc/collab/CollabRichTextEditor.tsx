import type { ComponentProps } from "react";

import { ConflictBanner } from "@/components/doc/collab/ConflictBanner";
import { OfflineLeaveGuard } from "@/components/doc/collab/OfflineLeaveGuard";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

interface CollabRichTextEditorProps
  extends Pick<ComponentProps<typeof RichTextEditor>, "value" | "onChange" | "onHeadingsChange" | "aria-label" | "attachTo" | "pageAuthor" | "holdOutsideImages"> {
  session: CollabSession;
}

// A body mounts empty and fills a frame or two later; the height of the one it replaces is held meanwhile, so what sits
// under it doesn't jump up and back, and a reader keeps their place when someone else's save reloads the room.
const HOLD_MS = 500;
const holds = new WeakMap<HTMLElement, ReturnType<typeof setTimeout>>();
const holdHeight = (shown: HTMLElement | null) => {
  if (!shown) return;
  return () => {
    const frame = shown.parentElement;
    if (!frame) return;
    clearTimeout(holds.get(frame));
    frame.style.minHeight = `${Math.max(shown.offsetHeight, parseFloat(frame.style.minHeight) || 0)}px`;
    holds.set(frame, setTimeout(() => (frame.style.minHeight = ""), HOLD_MS));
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
      <div key={session.key} ref={holdHeight}>
        <RichTextEditor {...editor} collab={{ doc: session.doc, provider: session.provider, user: session.user, seed: session.seed ?? editor.value, kept: session.kept, onKeptRefused: session.onKeptRefused }} />
      </div>
    )}
    {session.synced && !session.connected && <OfflineLeaveGuard provider={session.provider} />}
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
