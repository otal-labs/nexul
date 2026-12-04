import { useState } from "react";

import { MeetingPanel } from "@/components/calendar/MeetingPanel";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { useMeetingParams } from "@/hooks/useMeetingParams";

// The meeting named in the address opens over the calendar; closing it clears the address.
export const MeetingDialog = () => {
  const { meetingId, slot, close } = useMeetingParams();
  // The panel keeps showing its meeting while it fades out, after the address has let go of it.
  const [shown, setShown] = useState({ meetingId, slot });
  if (meetingId !== "" && (meetingId !== shown.meetingId || slot !== shown.slot)) setShown({ meetingId, slot });
  return (
    <Dialog open={meetingId !== ""} onOpenChange={(open) => !open && close()}>
      <DialogContent className="sm:max-w-md">
        <MeetingPanel meetingId={shown.meetingId} slot={shown.slot} />
      </DialogContent>
    </Dialog>
  );
};
