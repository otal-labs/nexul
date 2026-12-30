import { useState, type ReactNode } from "react";
import { Pressable, View } from "react-native";
import Animated, { interpolate, useAnimatedStyle } from "react-native-reanimated";

import { formatElapsed, groupSteps, listedAct, liveStepLabel, runDirectory, turnOutcome, turnPhrase, turnSpanSeconds, type TurnOutcome, type AgentStep } from "@nexul/client-core/agentSteps";

import { HandoffStepGroup } from "@/components/chat/HandoffStepGroup";
import { Orbit } from "@/components/Orbit";
import { ChevronRight, CircleCheck, CircleDashed, TriangleAlert } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { useEntrance, useReducedMotion } from "@/lib/motion";
import { cn } from "@/lib/utils";

interface HandoffTurnGroupProps {
  entries: AgentStep[];
  running: boolean;
  from: string | null;
  until: string | null;
}

const worked = (seconds: number | null): string => (seconds === null ? "Worked" : `Worked for ${formatElapsed(seconds)}`);

const sentence = (phrase: string): string => `${phrase.charAt(0).toUpperCase()}${phrase.slice(1)}`;

// The web's outcome mark: only a failed step takes a status hue.
const TurnGlyph = ({ outcome }: { outcome: TurnOutcome }) => (
  <>
    {outcome === "running" && <Orbit size={18} live />}
    {outcome === "failed" && <Icon as={TriangleAlert} aria-label="A step failed" className="size-4 text-destructive" />}
    {outcome === "unfinished" && <Icon as={CircleDashed} aria-label="Unfinished" className="size-4 text-muted-foreground" />}
    {outcome === "done" && <Icon as={CircleCheck} aria-label="Done" className="size-4 text-muted-foreground" />}
  </>
);

// The opened steps fade and rise 4px over 200ms, the compact empty state's entrance; a 150ms fade under reduced motion.
const Reveal = ({ children }: { children: ReactNode }) => {
  const reduced = useReducedMotion();
  const progress = useEntrance(reduced ? 150 : 200);
  const style = useAnimatedStyle(() => ({
    opacity: progress.get(),
    transform: [{ translateY: reduced ? 0 : interpolate(progress.get(), [0, 1], [4, 0]) }],
  }));
  return <Animated.View style={style}>{children}</Animated.View>;
};

// One turn of the helper agent: its outcome mark, the step in flight or "Worked for", and what it did, folding open to
// the steps on a rule dropped from the mark. Open while it runs, folded once it ends; the parent keys it by running so
// the fold resets when the turn finishes.
export const HandoffTurnGroup = ({ entries, running, from, until }: HandoffTurnGroupProps) => {
  const [open, setOpen] = useState(running);
  const title = running ? liveStepLabel(entries) : worked(turnSpanSeconds(entries, until, from));
  const phrase = sentence(turnPhrase(entries));
  const root = runDirectory(entries);
  const groups = groupSteps(entries);
  // A turn of one kind of step opens straight to its names, since its line already says how many.
  const bare = groups.length === 1 && groups[0] !== undefined && listedAct(groups[0]) !== null;
  return (
    <View>
      <Pressable
        role="button"
        aria-expanded={open}
        aria-label={phrase === "" ? title : `${title}, ${phrase}`}
        onPress={() => setOpen(!open)}
        className="min-h-11 flex-row items-center gap-2.5 active:opacity-60"
      >
        <TurnGlyph outcome={turnOutcome(entries, running)} />
        <View className="min-w-0 flex-1">
          <Text numberOfLines={1} className={cn("text-label", running ? "text-muted-foreground" : "font-medium")}>
            {title}
          </Text>
          {phrase !== "" && <Text className="text-row text-muted-foreground">{phrase}</Text>}
        </View>
        <Icon as={ChevronRight} className="size-3.5 text-muted-foreground" style={{ transform: [{ rotate: open ? "90deg" : "0deg" }] }} />
      </Pressable>
      {open && entries.length > 0 && (
        <Reveal>
          <View className="mb-2 ml-2 mt-0.5 border-l border-border pl-[18px]">
            {groups.map((group, i) => (
              <HandoffStepGroup key={`${group.act}-${i}`} group={group} root={root} running={running} bare={bare} />
            ))}
          </View>
        </Reveal>
      )}
    </View>
  );
};
