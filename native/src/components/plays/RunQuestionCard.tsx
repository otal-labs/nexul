import { useState } from "react";
import { View } from "react-native";

import { answerText, hasAnswer, optionValue, pickOnlyLine, type AnswerValue, type QuestionItem, type QuestionOption } from "@nexul/client-core/question";

import { ClarificationOptions } from "@/components/docs/clarification/ClarificationOptions";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Text } from "@/components/ui/text";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useAnswerRun, useCanActOnRun } from "@/hooks/TrailHooks";
import { cn } from "@/lib/utils";
import { buttonQuestion, type Trail } from "@/models/Trail";

// Two answers this short stand side by side; anything longer takes a line of its own.
const SHORT_LABEL = 14;

const isShort = (option: QuestionOption) => option.label.length <= SHORT_LABEL && !option.description;

interface TapAnswersProps {
  item: QuestionItem;
  // The option on its way, so its button alone says so.
  sending: string | undefined;
  disabled: boolean;
  onAnswer: (value: string) => void;
}

// One choice among up to three: each is a button, and the tap is the answer.
const TapAnswers = ({ item, sending, disabled, onAnswer }: TapAnswersProps) => (
  <View className={cn("gap-2 pt-2", item.options.length === 2 && item.options.every(isShort) && "flex-row")}>
    {item.options.map((option) => {
      const value = optionValue(option);
      return (
        <Button
          key={value}
          variant="outline"
          className={cn("bg-foreground/8 px-4 active:bg-foreground/15", item.options.length === 2 && item.options.every(isShort) && "flex-1")}
          aria-label={option.label}
          accessibilityHint={option.description}
          aria-busy={sending === value}
          disabled={disabled}
          onPress={() => onAnswer(value)}
        >
          <View className="shrink items-center">
            <Text className="text-center">{sending === value ? "Sending…" : option.label}</Text>
            {!!option.description && <Text className="text-center text-row font-normal text-muted-foreground">{option.description}</Text>}
          </View>
        </Button>
      );
    })}
  </View>
);

// Answered in place while the run waits on its starter, and the run goes on in the same trail; afterwards, or for
// anyone else, it reads the question with what was answered. bare leaves the surface to whoever holds it.
export const RunQuestionCard = ({ trail, bare = false }: { trail: Trail; bare?: boolean }) => {
  const canAnswer = useCanActOnRun(trail);
  const answer = useAnswerRun();
  const { data: me } = useFetchMe(true);
  const [picked, setPicked] = useState<{ requestId: string; drafts: Record<string, AnswerValue> }>({ requestId: "", drafts: {} });
  const question = trail.question;
  if (!question) return null;
  // The run's next question may use the same ids; what was picked for this one is no answer to it.
  const drafts = picked.requestId === question.request_id ? picked.drafts : {};
  const open = trail.state === "waiting" && question.answer === undefined && canAnswer;
  const mayType = (trail.teammates_steer ?? false) || me?.user.id === trail.starter_id;
  const ready = question.questions.every((item) => hasAnswer(drafts[item.id]));
  const tapped = open ? buttonQuestion(trail) : null;
  const draft = (item: QuestionItem, value: AnswerValue) => setPicked({ requestId: question.request_id, drafts: { ...drafts, [item.id]: value } });
  const send = (answers: Record<string, AnswerValue>) => answer.mutate({ trailId: trail.id, requestId: question.request_id, answers });
  // An answer that went through holds its buttons until the run's own frame moves it on, so a second tap can't answer again.
  const busy = answer.isPending || (answer.isSuccess && answer.variables.requestId === question.request_id);
  const sending = busy && tapped ? answer.variables?.answers[tapped.id]?.selected?.[0] : undefined;

  return (
    <View className={cn("gap-4", !bare && "rounded-xl p-4", !bare && (question.answer ? "bg-card" : "bg-brand-tint"))}>
      {question.questions.map((item) => (
        <View key={item.id} className="gap-1">
          {item.header && question.questions.length > 1 && <Text className="text-row font-medium text-muted-foreground">{item.header}</Text>}
          <Text className="text-body font-medium">{item.text}</Text>
          {tapped && <TapAnswers item={item} sending={sending} disabled={busy} onAnswer={(value) => send({ [item.id]: { selected: [value] } })} />}
          {tapped && !mayType && <Text className="pt-1 text-row text-muted-foreground">{pickOnlyLine(item)}</Text>}
          {tapped && mayType && (
            <Input
              aria-label="Something else"
              placeholder="Something else…"
              value={drafts[item.id]?.text ?? ""}
              onChangeText={(text) => draft(item, { text })}
              className="mt-1 h-auto min-h-12 bg-background/70"
            />
          )}
          {open && !tapped && <ClarificationOptions item={item} pickOnly={!mayType} draft={drafts[item.id]} onDraft={(value) => draft(item, value)} />}
          {!open && question.answer && <Text className="text-row text-muted-foreground">{answerText(question.answer.answers[item.id]) || "No answer"}</Text>}
          {!open && !question.answer && <Text className="text-row text-muted-foreground">{"Waiting for the starter's answer"}</Text>}
        </View>
      ))}
      {answer.error && <ErrorDisplay error={answer.error} className="px-0" />}
      {open && (!tapped || ready) && (
        <Button disabled={!ready || busy} onPress={() => send(drafts)}>
          <Text>{busy && !sending ? "Sending…" : "Send answer"}</Text>
        </Button>
      )}
    </View>
  );
};
