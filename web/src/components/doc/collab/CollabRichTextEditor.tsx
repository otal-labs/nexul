import type { ComponentProps } from "react";

import { ConflictBanner } from "@/components/doc/collab/ConflictBanner";
import type { CollabSession } from "@/components/doc/collab/useCollabSession";
import { DocBodyView } from "@/components/doc/DocBodyView";
import { RichTextEditor } from "@/components/doc/RichTextEditor";

interface CollabRichTextEditorProps
  extends Pick<ComponentProps<typeof RichTextEditor>, "value" | "onChange" | "onHeadingsChange" | "aria-label" | "attachTo" | "pageAuthor" | "holdOutsideImages"> {
  session: CollabSession;
}

// A body joined to its live room, read-only until its replay lands so typing into the empty doc never merges over it.
export const CollabRichTextEditor = ({ session, ...editor }: CollabRichTextEditorProps) => (
  <>
    {!session.synced && <DocBodyView body={editor.value} pageAuthor={editor.pageAuthor} holdOutsideImages={editor.holdOutsideImages} />}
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
  </>
);
