import { optionValue, pickOnlyLine, toggleOption, type AnswerValue, type QuestionItem, type QuestionOption } from "@nexul/client-core/question";
import { Pressable, View } from "react-native";

import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Text } from "@/components/ui/text";
import { haptics } from "@/lib/haptics";
import { cn } from "@/lib/utils";

interface ClarificationOptionsProps {
  item: QuestionItem;
  draft: AnswerValue | undefined;
  onDraft: (value: AnswerValue) => void;
  // The person may only pick among the options, and a line says why.
  pickOnly?: boolean;
}

interface OptionRowProps {
  option: QuestionOption;
  first: boolean;
  checked: boolean;
  multi: boolean;
  onPress: () => void;
}

// A whole-row target: the radio or checkbox shows the state, the row takes the touch and names it to a screen reader.
export const OptionRow = ({ option, first, checked, multi, onPress }: OptionRowProps) => (
  <Pressable
    role={multi ? "checkbox" : "radio"}
    aria-checked={checked}
    aria-label={option.label}
    onPress={() => {
      if (multi) haptics.toggle();
      if (!multi && !checked) haptics.selection();
      onPress();
    }}
    className={cn("-mx-3 min-h-12 flex-row items-start gap-3 rounded-md px-3 py-3 active:bg-accent", !first && "border-t border-border", checked && "bg-accent")}
  >
    <View pointerEvents="none" importantForAccessibility="no-hide-descendants" className="mt-0.5">
      {multi && <Checkbox checked={checked} onCheckedChange={() => {}} className="size-5" />}
      {!multi && <RadioGroupItem value={optionValue(option)} className="size-5" />}
    </View>
    <View className="min-w-0 flex-1">
      <Text className="leading-snug">{option.label}</Text>
      {option.description && <Text className="mt-0.5 text-sm leading-snug text-muted-foreground">{option.description}</Text>}
    </View>
  </Pressable>
);

// The answering part of one question: the option rows, and "Something else…" for the person's own words.
export const ClarificationOptions = ({ item, draft, onDraft, pickOnly = false }: ClarificationOptionsProps) => {
  const selected = draft?.selected ?? [];
  const hasOptions = item.options.length > 0;
  const multi = !!item.multi_select;
  const rows = item.options.map((option, i) => (
    <OptionRow
      key={optionValue(option)}
      option={option}
      first={i === 0}
      checked={selected.includes(optionValue(option))}
      multi={multi}
      onPress={() => onDraft(toggleOption(item, draft, optionValue(option)))}
    />
  ));
  return (
    <View>
      {hasOptions && (
        <View className="mt-2">
          {multi && rows}
          {!multi && (
            <RadioGroup value={selected[0] ?? ""} onValueChange={() => {}} className="gap-0">
              {rows}
            </RadioGroup>
          )}
        </View>
      )}
      {pickOnly && <Text className="mt-2 text-row text-muted-foreground">{pickOnlyLine(item)}</Text>}
      {!pickOnly && (
        <Input
          aria-label={hasOptions ? "Something else" : "Your answer"}
          placeholder={hasOptions ? "Something else…" : "Your answer"}
          value={draft?.text ?? ""}
          onChangeText={(text) => onDraft({ text })}
          className="mt-2 h-auto min-h-12"
        />
      )}
    </View>
  );
};
