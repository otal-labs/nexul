import { ShippedDeployRow } from "@/components/shipped/ShippedDeployRow";
import { ShippedTicketRow } from "@/components/shipped/ShippedTicketRow";
import type { Shipped } from "@nexul/client-core/shipped";

// Tickets first, then deploys, each with how many more the window holds than the rows show.
export const ShippedList = ({ shipped }: { shipped: Shipped }) => {
  const moreTickets = shipped.tickets_total - shipped.tickets.length;
  const moreDeploys = shipped.deploys_total - shipped.deploys.length;
  return (
    <ul>
      {shipped.tickets.map((ticket) => (
        <ShippedTicketRow key={ticket.id} ticket={ticket} />
      ))}
      {moreTickets > 0 && <li className="py-1 text-xs text-muted-foreground"><span className="font-mono tabular-nums">{moreTickets}</span> more tickets</li>}
      {shipped.deploys.map((deploy) => (
        <ShippedDeployRow key={deploy.id} deploy={deploy} />
      ))}
      {moreDeploys > 0 && <li className="py-1 text-xs text-muted-foreground"><span className="font-mono tabular-nums">{moreDeploys}</span> more deploys</li>}
    </ul>
  );
};
