import { useEffect, useRef, useState } from "react";

import type { CollabSession } from "@/components/doc/collab/useCollabSession";

// The title and body a live room commits; only the renaming client sends a title, so peers never stomp a rename.
export const useCollabCommit = (session: CollabSession | null, initialTitle: string, initialBody: string) => {
  const [title, setTitle] = useState(initialTitle);
  const titleRef = useRef(initialTitle);
  const bodyRef = useRef(initialBody);
  // Set by typing alone, so a cursor resting in the title is not an edit of it.
  const titleTypedRef = useRef(false);
  const titleDirtyRef = useRef(false);
  const lastCommittedTitleRef = useRef(initialTitle);
  const titleInputRef = useRef<HTMLTextAreaElement | null>(null);

  // Refs skip a re-render per keystroke; reading title clears dirty to avoid stomping peer renames.
  useEffect(() => {
    if (!session) return;
    session.setGetState(() => {
      const dirty = titleDirtyRef.current;
      titleDirtyRef.current = false;
      if (dirty) lastCommittedTitleRef.current = titleRef.current;
      return { title: dirty ? titleRef.current : "", body: bodyRef.current };
    });
    session.setOnRemoteTitle((remote) => {
      lastCommittedTitleRef.current = remote;
      // A peer renamed. Their title wins unless this input is mid-edit.
      if (titleTypedRef.current && document.activeElement === titleInputRef.current) return;
      setTitle(remote);
      titleRef.current = remote;
      titleTypedRef.current = false;
      titleDirtyRef.current = false;
    });
    return () => {
      // Mark dirty on unmount so an unconfirmed rename isn't lost when navigating away.
      if (titleRef.current.trim() !== "" && titleRef.current !== lastCommittedTitleRef.current) {
        titleDirtyRef.current = true;
        session.provider.markDirty();
      }
    };
  }, [session]);

  return {
    title,
    titleInputRef,
    onTitleChange: (value: string) => {
      setTitle(value);
      titleRef.current = value;
      titleTypedRef.current = true;
    },
    // Confirms on blur/Enter only — per-keystroke commits used to spam the updated event.
    confirmTitle: () => {
      titleTypedRef.current = false;
      // A title can't be empty, so an emptied one goes back to what is stored.
      if (titleRef.current.trim() === "") {
        setTitle(lastCommittedTitleRef.current);
        titleRef.current = lastCommittedTitleRef.current;
      }
      if (!session || titleRef.current === lastCommittedTitleRef.current) return;
      titleDirtyRef.current = true;
      session.provider.markDirty();
      session.provider.flushCommit();
    },
    onBodyChange: (json: string) => {
      bodyRef.current = json;
    },
  };
};
