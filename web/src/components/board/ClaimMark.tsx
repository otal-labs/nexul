import { LockKeyhole, LockKeyholeOpen } from "lucide-react";

import { claimTitle, type TicketClaim } from "@nexul/client-core/ticketClaim";

import { cn } from "@/lib/utils";

// A held ticket is muted like the card's other marks; a lapsed claim is a stall, so it takes the warning hue.
export const ClaimMark = ({ claim }: { claim?: TicketClaim | undefined }) => {
  if (!claim) return null;
  const title = claimTitle(claim);
  const Icon = claim.until ? LockKeyhole : LockKeyholeOpen;
  return (
    <Icon className={cn("size-3 shrink-0", claim.until ? "text-muted-foreground" : "text-warning")} role="img" aria-label={title}>
      <title>{title}</title>
    </Icon>
  );
};
