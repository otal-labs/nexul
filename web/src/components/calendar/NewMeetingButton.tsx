import { PlusIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { useMeetingFormDialog } from "@/hooks/useMeetingFormDialog";

// Everyone sees it; without calendar:write it is locked with the reason, where the role shows locked actions.
// Small like Subscribe beside it, so the header keeps its height when this lands after the permission check.
export const NewMeetingButton = () => {
  const { create } = useMeetingFormDialog();
  return (
    <ActionButton permission="calendar:write" verb="create meetings" icon={PlusIcon} size="sm" onClick={() => void create()}>
      New meeting
    </ActionButton>
  );
};
