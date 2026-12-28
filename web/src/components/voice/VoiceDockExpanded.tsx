import { Button } from "@/components/ui/button";
import { VoiceDockControls } from "@/components/voice/VoiceDockControls";
import { VoiceDockStatusRow } from "@/components/voice/VoiceDockStatusRow";
import type { VoiceCallStatus } from "@/stores/voiceCallStore";

interface VoiceDockExpandedProps {
  status: VoiceCallStatus;
  showControls: boolean;
  channelName: string;
  onLeave: () => void;
  onRetry: () => void;
}

export const VoiceDockExpanded = ({ status, showControls, channelName, onLeave, onRetry }: VoiceDockExpandedProps) => (
  <>
    <VoiceDockStatusRow status={status} channelName={channelName} onLeave={onLeave} />
    {status === "connected" && showControls && <VoiceDockControls />}
    {status === "error" && (
      <Button size="sm" variant="outline" className="mt-1.5 h-7 w-full" onClick={onRetry}>
        Retry
      </Button>
    )}
  </>
);
