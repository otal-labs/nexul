import { useMemo } from "react";

import { DocBodyView } from "@/components/doc/DocBodyView";
import { TICKET_PAGE_AUTHOR } from "@nexul/client-core/ticketText";
import type { Ticket } from "@/models/Ticket";
import { acceptanceCriteria } from "@/utils/AcceptanceCriteriaUtility";

interface AcceptanceCriteriaBlockProps {
  ticket: Ticket;
}

export const AcceptanceCriteriaBlock = ({ ticket }: AcceptanceCriteriaBlockProps) => {
  const criteria = useMemo(() => acceptanceCriteria(ticket.body), [ticket.body]);
  return (
    <div className="space-y-1">
      <h3 className="px-2 text-xs text-muted-foreground">What to check</h3>
      {criteria === "" && (
        <p role="status" className="px-2 text-sm text-muted-foreground">
          No Acceptance criteria section. Check what the description asks for.
        </p>
      )}
      {criteria !== "" && (
        <div className="px-2 [&_li_p]:text-balance!">
          <DocBodyView key={criteria} body={criteria} className="text-xs" pageAuthor={TICKET_PAGE_AUTHOR} />
        </div>
      )}
    </div>
  );
};
