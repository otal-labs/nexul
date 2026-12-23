import { NotebookPen } from "lucide-react";
import type { Room } from "livekit-client";

import { VoiceControlButton } from "@/components/voice/VoiceControlButton";
import { useCallConnection, useCallNotes, useSwitchCallNotes } from "@/hooks/CallNotesHooks";

// Shows once the Owner has set where speech becomes text; everyone in the call sees the notice the moment it is on.
export const CallNotesButton = ({ conversationId, room }: { conversationId: string; room: Room }) => {
  const connection = useCallConnection(room);
  const { data } = useCallNotes(conversationId, connection);
  const switchNotes = useSwitchCallNotes(conversationId, connection);
  if (!data?.available && !data?.running) return null;
  const on = !!data.running;
  return (
    <VoiceControlButton
      label={on ? "Stop notes" : "Take notes"}
      icon={NotebookPen}
      look={on ? "checked" : "plain"}
      pressed={on}
      onClick={() => {
        if (!switchNotes.isPending) switchNotes.mutate(!on);
      }}
    />
  );
};
