import { waitingCount } from "@nexul/client-core/clarification";
import { useState } from "react";

import { useFetchDocChangeRequests } from "@/hooks/DocChangeHooks";
import { useFetchDocClarification } from "@/hooks/DocHooks";

export type DocView = "doc" | "questions" | "changes";

// The side shown: the one the screen opened on, then the viewer's pick; a side with nothing on it falls back to the doc once its data says so.
export const useDocView = (docId: string, openedOn: DocView) => {
  const clarification = useFetchDocClarification(docId);
  const changeRequests = useFetchDocChangeRequests(docId);
  const [chosen, setChosen] = useState<DocView>(openedOn);
  const questions = !!clarification.data && clarification.data.rounds.length > 0;
  const changes = changeRequests.data?.open ?? 0;
  const waiting = clarification.data ? waitingCount(clarification.data) : 0;
  const offered = (side: DocView) =>
    side === "doc" || (side === "questions" && (questions || clarification.isPending)) || (side === "changes" && (changes > 0 || changeRequests.isPending));
  const view: DocView = offered(chosen) ? chosen : "doc";
  return { switchable: questions || changes > 0, questions, waiting, changes, view, setView: setChosen };
};
