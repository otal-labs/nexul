import LockKeyhole from "lucide-react-native/icons/lock-keyhole";
import LockKeyholeOpen from "lucide-react-native/icons/lock-keyhole-open";

import { claimTitle, claimValue, type TicketClaim } from "@nexul/client-core/ticketClaim";

import { ActionButton } from "@/components/action/ActionButton";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// A held ticket is muted like the row's other marks; a lapsed claim is a stall, so it takes the warning hue.
export const ClaimMark = ({ claim }: { claim?: TicketClaim | undefined }) => {
  if (!claim) return null;
  return (
    <Icon
      as={claim.until ? LockKeyhole : LockKeyholeOpen}
      className={cn("size-3.5", claim.until ? "text-muted-foreground" : "text-warning")}
      role="img"
      aria-label={claimTitle(claim)}
    />
  );
};

interface TicketClaimFieldProps {
  projectId: string;
  claim: TicketClaim;
  releasing: boolean;
  onRelease: () => void;
}

// Releasing frees a ticket a stopped agent kept; a role that can't write still reads who holds it.
export const TicketClaimField = ({ projectId, claim, releasing, onRelease }: TicketClaimFieldProps) => (
  <>
    <Text className={cn("shrink text-right text-sm", !claim.until && "text-warning")}>{claimValue(claim)}</Text>
    <ActionButton
      permission="tickets:write"
      projectId={projectId}
      verb="release a ticket's claim"
      name="Release claim"
      variant="outline"
      size="sm"
      className="-my-1 min-h-11"
      aria-label="Release claim"
      aria-busy={releasing}
      disabled={releasing}
      onPress={onRelease}
    >
      <Text>Release</Text>
    </ActionButton>
  </>
);
