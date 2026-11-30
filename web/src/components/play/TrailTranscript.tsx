import { type TrailState, segmentTranscript, type TranscriptSegment } from "@nexul/client-core/trail";

import { TrailQuestionCard } from "@/components/play/TrailQuestionCard";
import { TrailReplyProse } from "@/components/play/TrailReplyProse";
import { TrailTurnGroup } from "@/components/play/TrailTurnGroup";
import { TrailUserBubble } from "@/components/play/TrailUserBubble";
import type { ActivityEntry, Trail, TrailQuestion } from "@/models/Trail";

interface TrailTranscriptSegmentProps {
  trailId: string;
  segment: TranscriptSegment<ActivityEntry>;
}

// One block of the conversation; the question card reads its own trail from the cache, so only the id travels.
const TrailTranscriptSegment = ({ trailId, segment }: TrailTranscriptSegmentProps) => (
  <>
    {segment.kind === "user" && <TrailUserBubble body={segment.body} at={segment.at} via={segment.via} />}
    {segment.kind === "turn" && <TrailTurnGroup entries={segment.entries} running={segment.running} from={segment.from} until={segment.until} />}
    {segment.kind === "question" && (
      <div className="px-1 py-1">
        <TrailQuestionCard trailId={trailId} />
      </div>
    )}
    {segment.kind === "reply" && <TrailReplyProse text={segment.entry.detail || segment.entry.summary} />}
    {segment.kind === "note" && <p className="px-3 py-1 text-xs text-muted-foreground italic">{segment.text}</p>}
  </>
);

interface TrailTranscriptProps {
  trail: Trail;
  steps: ActivityEntry[];
  state: TrailState;
  question: TrailQuestion | null;
}

// The run as a conversation: the starter's bubbles on the right, the Agent's turn groups and final reply on the
// left, the question card and the runner's notes where they happened. The container scrolls, the blocks never do.
export const TrailTranscript = ({ trail, steps, state, question }: TrailTranscriptProps) => {
  const segments = segmentTranscript(trail, steps, state, question);
  return (
    <div className="flex flex-col gap-1">
      {segments.map((segment, i) => (
        <TrailTranscriptSegment key={`${segment.kind}-${i}`} trailId={trail.id} segment={segment} />
      ))}
    </div>
  );
};
