import { Link } from "react-router";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { baselineTicket, type VisualBaseline } from "@/models/VisualCheck";

interface BaselineSourceProps {
  baseline: VisualBaseline;
  /** The ticket on screen, which needs no link to itself. */
  ticketId: string;
}

export const BaselineSource = ({ baseline, ticketId }: BaselineSourceProps) => {
  const wsPath = useWorkspacePath();
  const { ticket_id: from, ticket_key: key, approved_by: person } = baseline;
  return (
    <span>
      approved by {person} on {from === ticketId && "this ticket"}
      {from && from !== ticketId && (
        <Link to={wsPath(`/tickets/${key ?? from}`)} className="underline underline-offset-2 hover:text-foreground">
          {baselineTicket(baseline)}
        </Link>
      )}
      {!from && baselineTicket(baseline)}
    </span>
  );
};
