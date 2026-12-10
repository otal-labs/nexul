import { LockKeyhole, LockKeyholeOpen } from "lucide-react";

import { cn } from "@/lib/utils";
import { claimTitle, type TicketClaim } from "@/models/Ticket";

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
