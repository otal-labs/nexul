import { useRouter } from "expo-router";
import { useCallback } from "react";

import { ticketQuery } from "@/hooks/TicketHooks";
import { useReadAhead } from "@/lib/readAhead";

// Opens a ticket from another tab over the board, its read already out; from a sheet the sheet closes first.
export const useOpenTicket = (fromSheet = false) => {
  const router = useRouter();
  const readAhead = useReadAhead();
  return useCallback(
    (id: string) => {
      readAhead(ticketQuery.options(id, ""));
      if (fromSheet) router.back();
      router.push(`/board/ticket/${id}`, { withAnchor: true });
    },
    [router, readAhead, fromSheet],
  );
};
