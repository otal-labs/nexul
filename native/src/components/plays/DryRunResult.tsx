import { router } from "expo-router";
import type { LucideIcon } from "lucide-react-native";
import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleDashed from "lucide-react-native/icons/circle-dashed";
import CircleMinus from "lucide-react-native/icons/circle-minus";
import CircleX from "lucide-react-native/icons/circle-x";
import Loader from "lucide-react-native/icons/loader";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { DRY_OUTCOME_WORDS, dryRunDetail, dryRunSummary, type DryOutcome, type DryRun, type DryRunLine } from "@nexul/client-core/dryRun";

import { FoldBar } from "@/components/chat/FoldBar";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

// What the queue would do with a ticket, in the web's icons and hues.
const LOOKS: Record<DryOutcome, { icon: LucideIcon; tone: string }> = {
  start: { icon: CircleCheck, tone: "text-success" },
  wait: { icon: Loader, tone: "text-muted-foreground" },
  not_run: { icon: CircleX, tone: "text-warning" },
  not_tried: { icon: CircleDashed, tone: "text-muted-foreground" },
  skip: { icon: CircleMinus, tone: "text-muted-foreground" },
  "": { icon: CircleMinus, tone: "text-muted-foreground" },
};

const DryRunRow = ({ line }: { line: DryRunLine }) => {
  const [promptOpen, setPromptOpen] = useState(false);
  const look = LOOKS[line.outcome];
  return (
    <View className="border-t border-border py-1">
      <Pressable
        role="link"
        aria-label={`${line.key} ${line.title}, ${DRY_OUTCOME_WORDS[line.outcome]}`}
        onPress={() => router.push(`/board/ticket/${line.ticket_id}`, { withAnchor: true })}
        className="min-h-11 flex-row items-start gap-3 rounded-md py-1.5 active:bg-accent"
      >
        <Icon as={look.icon} className={cn("mt-0.5 size-4", look.tone)} />
        <View className="min-w-0 flex-1 gap-0.5">
          <Text numberOfLines={2} className="text-body">
            <Text className="font-mono text-xs text-muted-foreground">{line.key} </Text>
            {line.title || line.key}
          </Text>
          <Text className="text-row text-muted-foreground">
            <Text className="text-row text-foreground">{DRY_OUTCOME_WORDS[line.outcome]}</Text>
            {dryRunDetail(line)}
          </Text>
        </View>
      </Pressable>
      {line.prompt !== "" && (
        <View className="gap-1 pb-1.5 pl-[22px]">
          <FoldBar label="Prompt" open={promptOpen} onToggle={() => setPromptOpen((open) => !open)} />
          {promptOpen && (
            <Text selectable className="rounded-md border border-border bg-background p-2 font-mono text-xs text-foreground">
              {line.prompt}
            </Text>
          )}
        </View>
      )}
    </View>
  );
};

// A Test's answer under its auto play: the tickets it would take with what the queue would do, then the rest folded.
export const DryRunResult = ({ run }: { run: DryRun }) => {
  const [leftOpen, setLeftOpen] = useState(false);
  const taken = run.lines.filter((line) => line.in);
  const left = run.lines.filter((line) => !line.in);
  return (
    <View aria-label="Test result" className="gap-1">
      <Text className="text-row text-foreground">{dryRunSummary(run)} Nothing was saved or started.</Text>
      {taken.map((line) => (
        <DryRunRow key={line.ticket_id} line={line} />
      ))}
      {left.length > 0 && (
        <View className="-ml-1.5">
          <FoldBar label={`Left out (${left.length})`} open={leftOpen} onToggle={() => setLeftOpen((open) => !open)} />
        </View>
      )}
      {leftOpen && left.map((line) => <DryRunRow key={line.ticket_id} line={line} />)}
    </View>
  );
};
