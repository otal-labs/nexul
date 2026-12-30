import { claimTitle, type TicketClaim } from "@nexul/client-core/ticketClaim";

import { LockKeyhole, LockKeyholeOpen } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { cn } from "@/lib/utils";

// A held ticket is muted like the row's other marks; a lapsed claim is a stall, so it takes the warning hue.
export const ClaimMark = ({ claim }: { claim?: TicketClaim | undefined }) => {
  if (!claim) return null;
  return (
    <Icon
      as={claim.until ? LockKeyhole : LockKeyholeOpen}
      className={cn("size-4", claim.until ? "text-muted-foreground" : "text-warning")}
      aria-label={claimTitle(claim)}
    />
  );
};
