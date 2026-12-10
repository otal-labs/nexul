import { BanIcon } from "lucide-react";

import { ConfirmDestroyButton } from "@/components/settings/ConfirmDestroyButton";
import { useDenyWaiting } from "@/hooks/ApprovalHooks";

// For a token asking faster than its owner can read: denies every waiting call; revoking the token stops the asking.
export const DenyAllWaitingButton = ({ tokenId, waiting }: { tokenId: string; waiting: number }) => {
  const deny = useDenyWaiting(tokenId);
  return (
    <div className="flex justify-end">
      <ConfirmDestroyButton
        icon={BanIcon}
        idleLabel={`Deny all ${waiting} waiting`}
        label="Deny every call of this token still waiting"
        confirmLabel="Deny all"
        labelled
        loading={deny.isPending}
        onConfirm={() => deny.mutate()}
      />
    </div>
  );
};
