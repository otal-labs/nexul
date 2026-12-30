import { ADD_COMPUTER_LEAD, AGENT_LINE_HINT, AGENT_LINE_TITLE, checksSummary, computerChecks, pairedThroughRunner, type CheckState } from "@nexul/client-core/addComputer";
import { COMMAND_OS_LABELS, CommandOs, computerCommands } from "@nexul/client-core/installCommands";
import { useState } from "react";
import { View } from "react-native";

import { CopyButton } from "@/components/CopyButton";
import { Dot } from "@/components/Dot";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Row } from "@/components/Row";
import { Segments } from "@/components/Segments";
import { Button } from "@/components/ui/button";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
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

const CHECK_DOT: Record<CheckState, string> = {
  waiting: "bg-faint",
  passed: "bg-success",
  warning: "bg-warning-mark",
  failed: "bg-destructive",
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
    <>
      <Text className="px-1 text-label text-muted-foreground">{ADD_COMPUTER_LEAD}</Text>
      <Well>
        <Segments
          label="System"
          value={os}
          onChange={setOs}
          segments={[
            { value: CommandOs.Unix, label: COMMAND_OS_LABELS[CommandOs.Unix] },
            { value: CommandOs.Windows, label: COMMAND_OS_LABELS[CommandOs.Windows] },
          ]}
        />
        <View className="gap-2.5 px-4 pb-3">
          <Text selectable aria-label="Install command" className="font-mono text-row">
            {command.lines.join("\n")}
          </Text>
          <View className="flex-row flex-wrap items-center gap-x-3 gap-y-2">
            <CopyButton value={command.lines.join("\n")} what="install command" />
            <Text className="shrink text-row text-muted-foreground">{command.note}</Text>
          </View>
          <Text className="text-row text-muted-foreground">
            {expired ? "This command expired before the computer used it." : "It works once, until "}
            {!expired && <Text className="text-row tabular-nums">{formatMessageTime(enrollment.expires_at)}</Text>}
            {!expired && ". T3 Code is installed too when the computer has none."}
          </Text>
          {expired && (
            <Button variant="outline" size="sm" className="self-start" aria-busy={renewing} disabled={renewing} onPress={onRenew}>
              <Text>{renewing ? "Making…" : "Make a new command"}</Text>
            </Button>
          )}
          {renewError && <ErrorDisplay error={renewError} className="px-0" />}
        </View>
      </Well>
      {enrollment.agent_prompt && !expired && (
        <Well title={AGENT_LINE_TITLE}>
          <View className="gap-2.5 px-4 pb-3">
            <Text className="text-row text-muted-foreground">{AGENT_LINE_HINT}</Text>
            <Text selectable aria-label="Line for an agent on the computer" className="font-mono text-row">
              {enrollment.agent_prompt}
            </Text>
            <View className="self-start">
              <CopyButton value={enrollment.agent_prompt} what="line for your agent" />
            </View>
          </View>
        </Well>
      )}
      <Well title="Checks" trailing={checksSummary(checks)}>
        <View accessibilityLiveRegion="polite">
          {checks.map((check) => (
            <View key={check.name} accessible aria-label={`${check.name}: ${check.label}, ${check.detail}`}>
              <Row
                inset
                leading={<Dot className={CHECK_DOT[check.state]} />}
                title={check.name}
                sub={<Text className="text-row text-muted-foreground">{check.detail}</Text>}
                trailing={<Text className={cn("text-row", CHECK_TONE[check.state])}>{check.label}</Text>}
              />
            </View>
          ))}
        </View>
      </Well>
      {paired && <Text className="px-1 text-label text-muted-foreground">Paired. Pick its providers and folders under Computers on the web.</Text>}
      <Button variant={paired ? "default" : "outline"} onPress={onDone}>
        <Text>Done</Text>
      </Button>
    </>
  );
};
