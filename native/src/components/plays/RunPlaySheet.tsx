import { useLocalSearchParams, useRouter } from "expo-router";
import { useState } from "react";
import { ScrollView, useWindowDimensions } from "react-native";

import { initialInputValues, missingInput, type PlayStage } from "@nexul/client-core/plays";

import { SheetBody } from "@/components/SheetBody";
import { isNeedsLocation } from "@/api/errors";
import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { RunPlayInputs } from "@/components/plays/RunPlayInputs";
import { SheetTitle } from "@/components/SheetTitle";
import { Text } from "@/components/ui/text";
import { Textarea } from "@/components/ui/textarea";
import { useApplicablePlaysAnswered, useFetchApplicablePlays } from "@/hooks/PlayHooks";
import { useRunPlay } from "@/hooks/TrailHooks";
import { runRoute, type PlayType } from "@/models/Play";

// Starts the play on this ticket, doc or stack (with the deploy it diagnoses) with its inputs and this run's own instructions, then opens the run to watch it.
export const RunPlaySheet = () => {
  const router = useRouter();
  const { height } = useWindowDimensions();
  const { playId, label, targetType, targetId, projectId, stage, deployId } = useLocalSearchParams<{
    playId: string;
    label: string;
    targetType: PlayType;
    targetId: string;
    projectId: string;
    stage?: string;
    deployId?: string;
  }>();
  const [instructions, setInstructions] = useState("");
  const [edits, setEdits] = useState<Record<string, string>>({});
  // The list the sheet opened from, so its inputs are cached already and follow a live edit of the play.
  const atStage = (stage || undefined) as PlayStage | undefined;
  const plays = useFetchApplicablePlays(projectId, targetType, atStage);
  const answered = useApplicablePlaysAnswered(projectId, targetType, atStage);
  const inputs = plays.data?.find((play) => play.id === playId)?.inputs ?? [];
  const values = { ...initialInputValues(inputs), ...edits };
  const missing = missingInput(inputs, values);
  const run = useRunPlay();

  const start = () =>
    run.mutate(
      { playId, input: {
        target_type: targetType,
        target_id: targetId,
        custom_instructions: instructions.trim(),
        ...(deployId && { deploy_id: deployId }),
        ...(inputs.length > 0 && { inputs: Object.fromEntries(inputs.map((input) => [input.name, values[input.name] ?? ""])) }),
      } },
      {
        onSuccess: (trail) => {
          router.back();
          router.push(runRoute(targetType === "ticket" ? "board" : "more", trail.id));
        },
      },
    );

  return (
    <SheetBody className="gap-4 px-5">
      <SheetTitle title={`Run ${label}`} className="px-0 pb-0" />
      <ScrollView style={{ maxHeight: height * 0.55 }} contentContainerClassName="gap-4" keyboardShouldPersistTaps="handled">
        {plays.error && <ErrorDisplay error={plays.error} className="px-0" />}
        {inputs.length > 0 && (
          <RunPlayInputs inputs={inputs} values={values} onChange={(name, value) => setEdits((prev) => ({ ...prev, [name]: value }))} projectId={projectId} />
        )}
        <Textarea
          aria-label="Instructions for this run"
          placeholder="Instructions for this run (optional)"
          value={instructions}
          onChangeText={setInstructions}
          numberOfLines={6}
        />
      </ScrollView>
      {run.error && <ErrorDisplay error={run.error} className="px-0" />}
      {isNeedsLocation(run.error) && (
        <Text className="text-row text-muted-foreground">Pick the computer on the web once, then runs from here go there too.</Text>
      )}
      {missing && <Text className="text-row text-muted-foreground">{`Fill in ${missing.name} to run.`}</Text>}
      <ActionButton
        permission="plays:run"
        projectId={projectId}
        verb="run plays"
        name={`Run ${label}`}
        aria-busy={run.isPending}
        disabled={plays.isLoading || !!missing || (inputs.length > 0 && !answered)}
        onPress={start}
      >
        <Text>{run.isPending ? "Starting…" : "Run"}</Text>
      </ActionButton>
    </SheetBody>
  );
};
