import { useRouter } from "expo-router";
import { useCallback } from "react";

import { ticketQuery } from "@/hooks/TicketHooks";
import { useReadAhead } from "@/lib/readAhead";

// Opens a ticket, its read already out: from another tab over the board, and from a sheet the sheet closes first.
export const useOpenTicket = (from: "tab" | "sheet" | "board" = "tab") => {
  const router = useRouter();
  const readAhead = useReadAhead();
  return useCallback(
    (id: string) => {
      readAhead(ticketQuery.options(id, ""));
      if (from === "board") return router.push(`/board/ticket/${id}`);
      if (from === "sheet") router.back();
      router.push(`/board/ticket/${id}`, { withAnchor: true });
    },
    [router, readAhead, from],
  );
};
