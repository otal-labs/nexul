import { useState } from "react";
import { Pressable, View } from "react-native";

import { formatElapsed } from "@nexul/client-core/agentSteps";
import { handoffsSpanSeconds, handoffTally, subAgentCount } from "@nexul/client-core/handoffs";

import { HandoffRow } from "@/components/chat/HandoffRow";
import { Check, ChevronRight, CircleDashed, TriangleAlert } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import type { Handoff, Message } from "@/models/Chat";

interface HandoffGroupProps {
  message: Message;
  handoffs: Handoff[];
}

// The agents an Agent reply handed work to: one quiet line, opening to a row per agent; the time shows once none runs.
export const HandoffGroup = ({ message, handoffs }: HandoffGroupProps) => {
  const [open, setOpen] = useState(false);
  const running = handoffs.some((h) => h.state === "running");
  const failed = handoffs.some((h) => h.state === "failed");
  const clean = handoffs.every((h) => h.state === "done");
  const seconds = running ? null : handoffsSpanSeconds(handoffs);
  const count = subAgentCount(handoffs.length);
  const tally = handoffTally(handoffs);
  const line = [seconds !== null && `Worked for ${formatElapsed(seconds)}`, count, !clean && tally].filter(Boolean).join(" · ");
  return (
    <View className="gap-1.5">
      <Pressable
        role="button"
        aria-expanded={open}
        aria-label={`${count}, ${tally}${seconds === null ? "" : `, ${formatElapsed(seconds)}`}`}
        onPress={() => setOpen(!open)}
        hitSlop={{ top: 8, bottom: 8 }}
        className="min-h-7 flex-row items-center gap-1.5 self-start active:opacity-60"
      >
        {failed && <Icon as={TriangleAlert} className="size-4 text-destructive" />}
        {!failed && clean && <Icon as={Check} className="size-4 text-muted-foreground" />}
        {!failed && !clean && !running && <Icon as={CircleDashed} className="size-4 text-muted-foreground" />}
        <Text numberOfLines={2} className="shrink text-label text-muted-foreground">
          {line}
        </Text>
        <Icon as={ChevronRight} className="size-3.5 text-muted-foreground" style={{ transform: [{ rotate: open ? "90deg" : "0deg" }] }} />
      </Pressable>
      {open && (
        <Well className="mb-1">
          {handoffs.map((handoff) => (
            <HandoffRow key={handoff.id} message={message} handoff={handoff} />
          ))}
        </Well>
      )}
    </View>
  );
};
