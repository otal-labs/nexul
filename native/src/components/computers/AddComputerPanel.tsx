import { ADD_COMPUTER_LEAD, AGENT_LINE_HINT, AGENT_LINE_TITLE, checksSummary, computerChecks, pairedThroughRunner, type CheckState } from "@nexul/client-core/addComputer";
import { COMMAND_OS_LABELS, CommandOs, computerCommands } from "@nexul/client-core/installCommands";
import { useState } from "react";
import { View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Microheader } from "@/components/Microheader";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { formatMessageTime, formatShortDay } from "@/lib/time";
import { cn } from "@/lib/utils";
import type { Computer, ComputerEnrollment } from "@/models/Computer";
import { useClockStore } from "@/stores/clockStore";

const CHECK_TONE: Record<CheckState, string> = {
  waiting: "text-muted-foreground",
  passed: "text-success",
  warning: "text-warning",
  failed: "text-destructive",
};

interface AddComputerPanelProps {
  enrollment: ComputerEnrollment;
  // The computer as the list last read it, which every pushed frame refreshes.
  computer: Computer;
  renewing: boolean;
  // Why the last Make a new command failed; the expired command stays shown with it.
  renewError: Error | null;
  onRenew: () => void;
  onDone: () => void;
}

// The one-time command for the computer and the line for an agent there, then the three checks it turns green.
export const AddComputerPanel = ({ enrollment, computer, renewing, renewError, onRenew, onDone }: AddComputerPanelProps) => {
  const [os, setOs] = useState<CommandOs>(CommandOs.Unix);
  const now = useClockStore((s) => s.now);
  const command = computerCommands(enrollment.commands)[os];
  const checks = computerChecks(computer, (iso) => formatShortDay(iso.slice(0, 10)));
  const paired = pairedThroughRunner(computer);
  const expired = !paired && !computer.runner && Date.parse(enrollment.expires_at) <= now;

  return (
    <View className="gap-4 rounded-xl border border-border bg-card p-4">
      <Text className="text-row text-muted-foreground">{ADD_COMPUTER_LEAD}</Text>
      <ToggleGroup type="single" variant="outline" value={os} onValueChange={(next) => next && setOs(next as CommandOs)} aria-label="System">
        <ToggleGroupItem value={CommandOs.Unix} isFirst className="min-h-11 px-3">
          <Text>{COMMAND_OS_LABELS[CommandOs.Unix]}</Text>
        </ToggleGroupItem>
        <ToggleGroupItem value={CommandOs.Windows} isLast className="min-h-11 px-3">
          <Text>{COMMAND_OS_LABELS[CommandOs.Windows]}</Text>
        </ToggleGroupItem>
      </ToggleGroup>
      <View className="gap-2">
        <Text selectable aria-label="Install command" className="rounded-lg bg-muted px-3 py-2.5 font-mono text-xs">
          {command.lines.join("\n")}
        </Text>
        <View className="flex-row flex-wrap items-center gap-x-3 gap-y-2">
          <CopyButton value={command.lines.join("\n")} what="install command" />
          <Text className="shrink text-xs text-muted-foreground">{command.note}</Text>
        </View>
        <Text className="text-xs text-muted-foreground">
          {expired ? "This command expired before the computer used it." : "It works once, until "}
          {!expired && <Text className="font-mono text-xs tabular-nums text-foreground">{formatMessageTime(enrollment.expires_at)}</Text>}
          {!expired && ". T3 Code is installed too when the computer has none."}
        </Text>
        {expired && (
          <Button variant="outline" size="sm" className="self-start" aria-busy={renewing} disabled={renewing} onPress={onRenew}>
            <Text>{renewing ? "Making…" : "Make a new command"}</Text>
          </Button>
        )}
        {renewError && <ErrorDisplay error={renewError} className="px-0" />}
      </View>
      {enrollment.agent_prompt && !expired && (
        <View className="gap-2">
          <Text className="text-xs">
            <Text className="text-xs font-medium">{AGENT_LINE_TITLE}</Text>
            <Text className="text-xs text-muted-foreground">{` · ${AGENT_LINE_HINT}`}</Text>
          </Text>
          <Text selectable aria-label="Line for an agent on the computer" className="rounded-lg bg-muted px-3 py-2.5 font-mono text-xs">
            {enrollment.agent_prompt}
          </Text>
          <View className="self-start">
            <CopyButton value={enrollment.agent_prompt} what="line for your agent" />
          </View>
        </View>
      )}
      <View accessibilityLiveRegion="polite" className="gap-2">
        <View className="flex-row items-center justify-between">
          <Microheader>Checks</Microheader>
          <Text className="font-mono text-xs tabular-nums text-muted-foreground">{checksSummary(checks)}</Text>
        </View>
        {checks.map((check) => (
          <View key={check.name} accessible aria-label={`${check.name}: ${check.label}, ${check.detail}`} className="gap-0.5">
            <View className="flex-row items-baseline justify-between gap-3">
              <Text className="shrink text-row">{check.name}</Text>
              <Text className={cn("font-mono text-xs", CHECK_TONE[check.state])}>{check.label}</Text>
            </View>
            <Text className="font-mono text-xs text-muted-foreground">{check.detail}</Text>
          </View>
        ))}
      </View>
      {paired && <Text className="text-xs text-muted-foreground">Paired. Pick its providers and folders under Computers on the web.</Text>}
      <Button variant={paired ? "default" : "outline"} onPress={onDone}>
        <Text>Done</Text>
      </Button>
    </View>
  );
};
