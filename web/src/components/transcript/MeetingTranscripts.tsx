import { FileTextIcon } from "lucide-react";
import { Link } from "react-router";

import { useMeetingTranscripts } from "@/hooks/CallNotesHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { formatCalendarTime } from "@/utils/TimeUtility";

// The transcripts notes left on this meeting; nothing shows when its call had none.
export const MeetingTranscripts = ({ meetingId }: { meetingId: string }) => {
  const { data } = useMeetingTranscripts(meetingId);
  const wsPath = useWorkspacePath();
  if (!data?.length) return null;
  return (
    <ul aria-label="Call transcripts" className="space-y-1">
      {data.map((t) => (
        <li key={t.id}>
          <Link to={wsPath(`/transcripts/${t.id}`)} className="inline-flex items-center gap-2 text-sm underline-offset-4 hover:underline">
            <FileTextIcon className="size-4 text-muted-foreground" aria-hidden />
            Transcript, {formatCalendarTime(t.started_at)}
          </Link>
        </li>
      ))}
    </ul>
  );
};
