import type { Participant } from "livekit-client";

import { OverflowCount } from "@/components/OverflowCount";
import { VoiceStripAvatar } from "@/components/voice/VoiceStripAvatar";
import { useElementSize } from "@/hooks/useElementSize";
import { cn } from "@/lib/utils";

interface VoiceStripProps {
  participants: Participant[];
  /** End when a caption sits at the strip's left; centre under a centred tile. */
  align?: "end" | "center";
}

const AVATAR = 28;
const MORE = 40;

// People as 24px avatars on one line; those who don't fit go behind a +N that lists them.
export const VoiceStrip = ({ participants, align = "end" }: VoiceStripProps) => {
  const [ref, { width }] = useElementSize<HTMLDivElement>();
  const fits = Math.max(1, Math.floor((width - MORE) / AVATAR));
  const shown = participants.length > fits ? fits : participants.length;
  return (
    <div ref={ref} className={cn("flex min-w-0 flex-1 items-center gap-1", align === "end" ? "justify-end" : "justify-center")}>
      {participants.slice(0, shown).map((participant) => (
        <VoiceStripAvatar key={participant.identity} participant={participant} />
      ))}
      {shown < participants.length && (
        <OverflowCount
          label={`${participants.length - shown} more in the call`}
          items={participants.slice(shown).map((participant) => `${participant.name || participant.identity}${participant.isLocal ? " (you)" : ""}`)}
          className="ml-1 flex h-6 items-center px-1.5 text-xs text-muted-foreground hover:bg-accent"
        />
      )}
    </div>
  );
};
