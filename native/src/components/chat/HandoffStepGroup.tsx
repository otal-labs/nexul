import { memo } from "react";
import { View } from "react-native";

import { groupHeadline, isFailedStep, isMcpTool, listedAct, stepAct, stepPhrase, type ListedAct, type StepAct, type StepGroup, type AgentStep } from "@nexul/client-core/agentSteps";

import { CircleX, FilePen, FileSearch, type Glyph, Plug, SquareTerminal, Wrench } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface HandoffStepGroupProps {
  group: StepGroup<AgentStep>;
  // root is the run's directory, cut from the front of its commands.
  root: string | null;
  // running reads an unanswered call in the present.
  running: boolean;
  // bare leaves a group's count out where the turn's own line already says it.
  bare?: boolean;
}

// The web's step icons: a file search for reads, a file pen for edits, a terminal for a command, a plug for an MCP
// call, a wrench for any other tool.
const iconOf = (act: StepAct, tool: string | undefined): Glyph => {
  if (act === "explore") return FileSearch;
  if (act === "edit") return FilePen;
  if (act === "command") return SquareTerminal;
  return isMcpTool(tool) ? Plug : Wrench;
};

const StepIcon = ({ act, tool }: { act: StepAct; tool: string | undefined }) => <Icon as={iconOf(act, tool)} className="size-4 text-muted-foreground" />;

const Failed = () => (
  <View className="flex-row items-center gap-1">
    <Icon as={CircleX} className="size-3.5 text-destructive" />
    <Text className="text-micro text-muted-foreground">failed</Text>
  </View>
);

// A search reads as its quoted pattern, a file as its name alone, a command as commandText reads it.
const nameOf = (step: AgentStep, root: string | null): string => {
  const { verb, object } = stepPhrase(step, false, root);
  if (stepAct(step) === "explore" && verb.startsWith("Searched")) return `“${object}”`;
  return object;
};

const NameLineView = ({ step, root }: { step: AgentStep; root: string | null }) => {
  const failed = isFailedStep(step);
  const name = nameOf(step, root);
  return (
    <View accessible aria-label={failed ? `${name}, failed` : name} className="flex-row items-center gap-1.5 pl-6">
      <Text numberOfLines={1} className={cn("shrink font-mono text-micro leading-5 text-soft-foreground", failed && "text-destructive")}>
        {name}
      </Text>
      {failed && <Failed />}
    </View>
  );
};

const NameLine = memo(NameLineView);

const StepList = ({ act, entries, root, bare }: { act: ListedAct; entries: AgentStep[]; root: string | null; bare: boolean }) => (
  <View className="gap-0.5 py-1">
    {!bare && (
      <View className="flex-row items-center gap-2">
        <StepIcon act={act} tool={undefined} />
        <Text className="text-label text-muted-foreground">{groupHeadline(act, entries, false)}</Text>
      </View>
    )}
    {entries.map((step, i) => (
      <NameLine key={`${step.call_id ?? step.at}-${i}`} step={step} root={root} />
    ))}
  </View>
);

const StepLine = ({ step, root, running }: { step: AgentStep; root: string | null; running: boolean }) => {
  const { verb, object } = stepPhrase(step, running && step.kind === "tool_call", root);
  const failed = isFailedStep(step);
  return (
    <View accessible aria-label={`${verb} ${object}${failed ? ", failed" : ""}`} className="flex-row items-center gap-2 py-1">
      <StepIcon act={stepAct(step)} tool={step.tool} />
      <Text className="text-label text-muted-foreground">{verb}</Text>
      <Text numberOfLines={1} className="shrink font-mono text-micro text-soft-foreground">
        {object}
      </Text>
      {failed && <Failed />}
    </View>
  );
};

// One step group of a helper's turn, the web's rows in the phone's type: neighbouring files or commands under a count,
// one name a line; a lone command or tool as its icon, verb and mono name; the helper's own sentence as text.
const HandoffStepGroupView = ({ group, root, running, bare = false }: HandoffStepGroupProps) => {
  const first = group.entries[0];
  const listed = listedAct(group);
  return (
    <>
      {listed !== null && <StepList act={listed} entries={group.entries} root={root} bare={bare} />}
      {listed === null && first && group.act === "say" && (
        <Text className={cn("py-1 text-label text-soft-foreground", first.kind === "note" && "italic text-muted-foreground")}>{first.detail || first.summary}</Text>
      )}
      {listed === null && first && group.act !== "say" && <StepLine step={first} root={root} running={running} />}
    </>
  );
};

// A live run hands over new groups with every step, but a step it already had stays the same object.
const sameGroup = (a: HandoffStepGroupProps, b: HandoffStepGroupProps) =>
  a.root === b.root &&
  a.running === b.running &&
  a.bare === b.bare &&
  a.group.act === b.group.act &&
  a.group.entries.length === b.group.entries.length &&
  a.group.entries.every((step, i) => step === b.group.entries[i]);

export const HandoffStepGroup = memo(HandoffStepGroupView, sameGroup);
