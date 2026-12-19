import { QueryClient } from "@tanstack/react-query";

import { getProvenTicketsKey, getTicketEvidenceKey } from "@/hooks/TicketEvidenceHooks";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const staleAfter = (cause: string) => {
  const client = new QueryClient();
  client.setQueryData([getTicketEvidenceKey, "t-1"], null);
  client.setQueryData([getTicketEvidenceKey, "t-2"], null);
  client.setQueryData([getProvenTicketsKey, "p-1"], {});
  client.setQueryData([getProvenTicketsKey, "p-2"], {});
  dispatch(client)({ topic: "ticket.evidence_changed", payload: { ticket_id: "t-1", project_id: "p-1", cause } } as never);
  return client
    .getQueryCache()
    .getAll()
    .filter((q) => q.state.isInvalidated)
    .map((q) => q.queryKey.join(" "));
};

describe("evidence live frames", () => {
  test("a moved head refetches that ticket's evidence and its board's proven set, nothing else", () => {
    expect(staleAfter("checks")).toEqual([`${getTicketEvidenceKey} t-1`, `${getProvenTicketsKey} p-1`]);
  });

  test("a CI report never proves a ticket, so the board's proven set stays", () => {
    expect(staleAfter("report")).toEqual([`${getTicketEvidenceKey} t-1`]);
  });
});
