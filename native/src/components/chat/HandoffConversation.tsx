import { View } from "react-native";

import { segmentSteps } from "@nexul/client-core/agentSteps";

import { HandoffThoughtLine } from "@/components/chat/HandoffThoughtLine";
import { HandoffTurnGroup } from "@/components/chat/HandoffTurnGroup";
import { HarnessProviderMark } from "@/components/chat/HarnessProviderMark";
import { MessageBody } from "@/components/chat/MessageBody";
import { Orbit } from "@/components/Orbit";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { ScreenScroll } from "@/components/screen/Screen";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { cn } from "@/lib/utils";
import { handoffStateDot, handoffStateLabel, type Handoff } from "@/models/Chat";

interface HandoffConversationProps {
  handoff: Handoff;
}

const HandoffMeta = ({ handoff }: HandoffConversationProps) => (
  <>
    <View className={cn("size-2 rounded-full", handoffStateDot(handoff.state))} />
    <Text className="text-label text-muted-foreground">{handoffStateLabel(handoff.state)}</Text>
    {handoff.model !== "" && (
      <View className="min-w-0 shrink flex-row items-center gap-1.5">
        <HarnessProviderMark driver={handoff.driver} />
        <Text numberOfLines={1} className="shrink text-label text-muted-foreground">
          {handoff.model}
        </Text>
      </View>
    )}
  </>
);

// The helper's prompt, its turns folded between the messages and thoughts it had on the way, then its reply.
export const HandoffConversation = ({ handoff }: HandoffConversationProps) => (
  <ScreenScroll>
    <RecordTitle title={handoff.title} meta={<HandoffMeta handoff={handoff} />} />
    <Well title="Asked" className="mx-4 pb-3">
      <View className="gap-3 px-4">
        <MessageBody body={handoff.prompt} />
      </View>
    </Well>
    <View className="gap-4 px-5 pt-4">
      {handoff.steps.length > 0 && (
        <View className="gap-2">
          {segmentSteps(handoff.steps, handoff.state === "running").map((segment, i) => (
            <View key={`${segment.kind}-${i}`}>
              {segment.kind === "turn" && <HandoffTurnGroup key={String(segment.running)} entries={segment.entries} running={segment.running} from={segment.from} until={segment.until} />}
              {segment.kind === "reply" && <MessageBody body={segment.entry.detail || segment.entry.summary} />}
              {segment.kind === "thought" && <HandoffThoughtLine text={segment.entry.detail || segment.entry.summary} />}
            </View>
          ))}
        </View>
      )}
      {handoff.state === "running" && handoff.steps.length === 0 && (
        <View className="min-h-11 flex-row items-center gap-2.5">
          <Orbit size={20} live />
          <Text className="text-label text-muted-foreground">Working</Text>
        </View>
      )}
      {handoff.reply !== "" && (
        <View className="gap-1.5">
          <Text role="heading" className="text-label font-medium text-muted-foreground">
            Reply
          </Text>
          <View className="gap-3">
            <MessageBody body={handoff.reply} />
          </View>
        </View>
      )}
      {handoff.state !== "running" && handoff.reply === "" && (
        <Text className="text-label text-muted-foreground">{handoff.state === "left_running" ? "Still running in T3 Code." : "No reply came back."}</Text>
      )}
    </View>
  </ScreenScroll>
);
