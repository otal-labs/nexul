import { useFetchDoc, useFetchDocClarification } from "@/hooks/DocHooks";
import { useFetchTicketsByDoc } from "@/hooks/TicketHooks";

// What an open doc's page reads before it can show. The questions and tickets come beside the doc, so a page opening on
// its Questions or Tickets view doesn't flash the article first.
export const useOpenDoc = (docId: string | undefined) => {
  useFetchDocClarification(docId);
  useFetchTicketsByDoc(docId);
  return useFetchDoc(docId);
};
