import { Platform, View } from "react-native";

import type { PlayInput } from "@nexul/client-core/plays";

import { ActionSwitch } from "@/components/action/ActionSwitch";
import { OptionRow } from "@/components/docs/clarification/ClarificationOptions";
import { Microheader } from "@/components/Microheader";
import { Input } from "@/components/ui/input";
import { RadioGroup } from "@/components/ui/radio-group";
import { Text } from "@/components/ui/text";

interface RunPlayInputsProps {
  inputs: PlayInput[];
  values: Record<string, string>;
  onChange: (name: string, value: string) => void;
  projectId: string;
}

const InputLabel = ({ input }: { input: PlayInput }) => (
  <Text className="shrink font-mono text-row">
    {input.name}
    {input.required && <Text className="text-row text-muted-foreground"> · required</Text>}
  </Text>
);

const InputField = ({ input, value, onChange, projectId }: { input: PlayInput; value: string; onChange: (value: string) => void; projectId: string }) => {
  if (input.type === "boolean") {
    return (
      <View className="min-h-12 flex-row items-center justify-between gap-3">
        <InputLabel input={input} />
        <ActionSwitch permission="plays:run" projectId={projectId} verb="run plays" label={input.name} value={value === "true"} onValueChange={(on) => onChange(String(on))} />
      </View>
    );
  }
  if (input.type === "choice") {
    return (
      <View role="radiogroup" aria-label={input.name}>
        <InputLabel input={input} />
        <RadioGroup value={value} onValueChange={() => {}} className="mt-1 gap-0">
          {(input.options ?? []).map((option, i) => (
            <OptionRow key={option} option={{ label: option }} first={i === 0} checked={value === option} multi={false} onPress={() => onChange(option)} />
          ))}
        </RadioGroup>
      </View>
    );
  }
  return (
    <View className="gap-1.5">
      <InputLabel input={input} />
      <Input
        aria-label={input.name}
        value={value}
        onChangeText={onChange}
        // A decimal pad has no minus sign, and a play's number input takes negatives.
        keyboardType={input.type === "number" ? Platform.select({ ios: "numbers-and-punctuation", default: "numeric" }) : "default"}
        autoCapitalize="none"
        autoCorrect={false}
      />
    </View>
  );
};

// The values the play asks for, one field per input, typed as the play declares them (ADR 0293).
export const RunPlayInputs = ({ inputs, values, onChange, projectId }: RunPlayInputsProps) => (
  <View className="gap-3">
    <Microheader>Inputs</Microheader>
    {inputs.map((input) => (
      <InputField key={input.name} input={input} value={values[input.name] ?? ""} onChange={(value) => onChange(input.name, value)} projectId={projectId} />
    ))}
  </View>
);
