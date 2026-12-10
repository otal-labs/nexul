import { Headphones } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useCallOccupied } from "@/hooks/VoiceHooks";
import { useVoiceCallStore } from "@/stores/voiceCallStore";

interface HuddleButtonProps {
  conversationId: string;
  /** What the call is named in the dock and in "You're in …". */
  label: string;
}

// A thread's call runs in its own room (ADR 0289); once you are in it, the call row carries the controls.
export const HuddleButton = ({ conversationId, label }: HuddleButtonProps) => {
  const occupied = useCallOccupied(conversationId);
  const inThis = useVoiceCallStore((s) => s.activeConversationId === conversationId);
  const join = useVoiceCallStore((s) => s.join);
  if (inThis) return null;
  const text = occupied ? "Join the huddle" : "Start a huddle";
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button type="button" variant="ghost" size="icon" aria-label={text} className="size-7 text-muted-foreground hover:text-foreground" onClick={() => void join(conversationId, label)}>
          <Headphones className="size-4" aria-hidden />
        </Button>
      </TooltipTrigger>
      <TooltipContent>{text}</TooltipContent>
    </Tooltip>
  );
};
