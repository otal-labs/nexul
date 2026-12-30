import { LegendList } from "@legendapp/list/react-native";
import { memo, useCallback, useMemo, useState, type ReactElement } from "react";
import { View } from "react-native";

import { isTrailActive, segmentTranscript, type TranscriptSegment } from "@nexul/client-core/trail";
import type { AgentStep } from "@nexul/client-core/agentSteps";

import { HandoffTurnGroup } from "@/components/chat/HandoffTurnGroup";
import { MessageBody } from "@/components/chat/MessageBody";
import { RunQuestionCard } from "@/components/plays/RunQuestionCard";
import { useScreenList } from "@/components/screen/Screen";
import { Text } from "@/components/ui/text";
import type { Trail } from "@/models/Trail";

type Segment = TranscriptSegment<AgentStep>;

// The starter's words as a bubble on the right, as the web's transcript draws them; a teammate's steer or another harness is named above it.
const StarterBubble = ({ body, via }: { body: string; via: string | null }) => (
  <View className="max-w-[82%] gap-1 self-end">
    {via !== null && <Text className="self-end px-1 text-row text-muted-foreground">{via.startsWith("@") ? via : `via ${via}`}</Text>}
    <View className="rounded-xl bg-secondary px-4 py-2.5">
      <MessageBody body={body} />
    </View>
  </View>
);

interface TranscriptRowProps {
  segment: Segment;
  // Read by the question alone, so only its row follows the run itself.
  trail: Trail;
}

const TranscriptRowView = ({ segment, trail }: TranscriptRowProps) => (
  <View className="px-5 pb-3">
    {segment.kind === "user" && <StarterBubble body={segment.body} via={segment.via} />}
    {segment.kind === "turn" && <HandoffTurnGroup key={String(segment.running)} entries={segment.entries} running={segment.running} from={segment.from} until={segment.until} />}
    {segment.kind === "question" && (
      <View className="-mx-1">
        <RunQuestionCard trail={trail} />
      </View>
    )}
    {segment.kind === "reply" && <MessageBody body={segment.entry.detail || segment.entry.summary} />}
    {segment.kind === "note" && <Text className="text-row text-muted-foreground">{segment.text}</Text>}
  </View>
);

const sameSteps = (a: AgentStep[], b: AgentStep[]) => a.length === b.length && a.every((step, i) => step === b[i]);

// Each frame cuts the whole run into segments again, though all but the last read as they did.
const sameSegment = (a: Segment, b: Segment): boolean => {
  if (a.kind === "turn" && b.kind === "turn") return a.running === b.running && a.from === b.from && a.until === b.until && sameSteps(a.entries, b.entries);
  if (a.kind === "reply" && b.kind === "reply") return a.entry === b.entry;
  if (a.kind === "user" && b.kind === "user") return a.body === b.body && a.via === b.via;
  return a.kind === "note" && b.kind === "note" && a.text === b.text;
};

const TranscriptRow = memo(TranscriptRowView, (a, b) => sameSegment(a.segment, b.segment) || (a.segment.kind === "question" && b.segment.kind === "question" && a.trail === b.trail));

interface RunTranscriptProps {
  trail: Trail;
  header: ReactElement;
  // The open question stands under the title instead of where it was asked.
  asks: boolean;
}

// The run as a conversation: the starter's bubbles, the Agent's turns folded, the question where it was asked, the reply as
// prose, and the runner's own lines muted.
export const RunTranscript = ({ trail, header, asks }: RunTranscriptProps) => {
  const { progressViewOffset: _, ...list } = useScreenList();
  // Once seen working it is followed through its end, whose reply lands as it stops; a run opened finished holds still as its folds open.
  const [followed, setFollowed] = useState(false);
  if (!followed && isTrailActive(trail.state)) setFollowed(true);
  const segments = useMemo(
    () => segmentTranscript(trail, trail.activity, trail.state, trail.question ?? null).filter((segment) => !(asks && segment.kind === "question")),
    [trail, asks],
  );
  const renderSegment = useCallback(({ item }: { item: Segment }) => <TranscriptRow segment={item} trail={trail} />, [trail]);
  return (
    <LegendList
      {...list}
      className="flex-1"
      data={segments}
      // Segments only ever join the end, so a place in the list is a name.
      keyExtractor={(segment, i) => `${segment.kind}-${i}`}
      renderItem={renderSegment}
      estimatedItemSize={64}
      recycleItems={false}
      maintainScrollAtEnd={followed}
      keyboardShouldPersistTaps="handled"
      ListHeaderComponent={header}
    />
  );
};
