import { View } from "react-native";

import { Text } from "@/components/ui/text";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { DocView } from "@/hooks/useDocView";

interface DocViewSwitchProps {
  view: DocView;
  // Whether the doc has a round of questions, so the Questions side is offered.
  questions: boolean;
  waiting: number;
  changes: number;
  onChange: (view: DocView) => void;
}

const Count = ({ n }: { n: number }) => <Text className="font-mono text-xs leading-snug text-muted-foreground">{n}</Text>;

// The "Doc | Questions N | Changes N" switch under the title; each count is what waits on someone, and the only marker on the doc.
export const DocViewSwitch = ({ view, questions, waiting, changes, onChange }: DocViewSwitchProps) => (
  <View className="px-5 pb-4">
    <ToggleGroup
      type="single"
      variant="outline"
      value={view}
      // Pressing the active item reports an empty value; the current view stays.
      onValueChange={(value) => value && onChange(value as DocView)}
      aria-label="Doc sides"
      className="w-full"
    >
      <ToggleGroupItem value="doc" isFirst className="min-h-12 flex-1" aria-label="Doc">
        <Text>Doc</Text>
      </ToggleGroupItem>
      {questions && (
        <ToggleGroupItem
          value="questions"
          isLast={changes === 0}
          className="min-h-12 flex-1"
          aria-label={waiting > 0 ? `Questions, ${waiting} waiting` : "Questions"}
        >
          <Text>Questions</Text>
          {waiting > 0 && <Count n={waiting} />}
        </ToggleGroupItem>
      )}
      {changes > 0 && (
        <ToggleGroupItem value="changes" isLast className="min-h-12 flex-1" aria-label={`Changes, ${changes} waiting`}>
          <Text>Changes</Text>
          <Count n={changes} />
        </ToggleGroupItem>
      )}
    </ToggleGroup>
  </View>
);
