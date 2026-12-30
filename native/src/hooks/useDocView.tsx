import { waitingCount } from "@nexul/client-core/clarification";
import { useState } from "react";

import { isNotFound } from "@/api/errors";
import { useFetchDocChangeRequests } from "@/hooks/DocChangeHooks";
import { useFetchDocComments } from "@/hooks/DocCommentHooks";
import { useFetchDocClarification } from "@/hooks/DocHooks";

export type DocView = "doc" | "comments" | "questions" | "changes";

// The side shown: the one the screen opened on, then the viewer's pick; a side with nothing on it falls back to the doc once its data says so.
export const useDocView = (docId: string, openedOn: DocView) => {
  const clarification = useFetchDocClarification(docId);
  const changeRequests = useFetchDocChangeRequests(docId);
  const thread = useFetchDocComments(docId);
  const [chosen, setChosen] = useState<DocView>(openedOn);
  const questions = !!clarification.data && clarification.data.rounds.length > 0;
  const changes = changeRequests.data?.open ?? 0;
  const waiting = clarification.data ? waitingCount(clarification.data) : 0;
  const roots = thread.data?.comments.filter((c) => !!c.anchor) ?? [];
  // A failed read keeps its side, which says why; a server without comments answers not found.
  const comments = roots.length > 0 || (!!thread.error && !isNotFound(thread.error));
  const offered: Record<DocView, boolean> = {
    doc: true,
    comments: comments || thread.isPending,
    questions: questions || clarification.isPending,
    changes: changes > 0 || changeRequests.isPending,
  };
  return {
    switchable: questions || changes > 0 || comments,
    comments,
    openComments: roots.filter((c) => !c.resolved_at).length,
    questions,
    waiting,
    changes,
    view: offered[chosen] ? chosen : "doc",
    setView: setChosen,
  };
};
