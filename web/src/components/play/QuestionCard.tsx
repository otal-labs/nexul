import { useState, type KeyboardEvent } from "react";
import { createPortal } from "react-dom";

import { hasAnswer, optionValue, toggleOption, type AnswerValue, answerText } from "@nexul/client-core/question";

import { Button } from "@/components/ui/button";
import { QuestionStep } from "@/components/questions/QuestionStep";
import { useQuestionDock } from "@/hooks/useQuestionDock";
import type { HarnessQuestion, QuestionAnswer, QuestionAnswers } from "@/models/Question";
import { isComposing } from "@/lib/composing";
import { cn } from "@/lib/utils";

interface QuestionAnsweredListProps {
  question: HarnessQuestion;
  answer: QuestionAnswer | undefined;
}

interface AnsweredItemProps {
  text: string;
  given: string;
}

const AnsweredItem = ({ text, given }: AnsweredItemProps) => (
  <li className="py-1.5">
    <p className="text-sm">{text}</p>
    {given !== "" && <p className="font-mono text-xs text-muted-foreground">→ {given}</p>}
  </li>
);

// The card once it can no longer be answered here: each question with the answer that was given, if any.
const QuestionAnsweredList = ({ question, answer }: QuestionAnsweredListProps) => (
  <ul className="divide-y divide-border">
    {question.questions.map((item) => (
      <AnsweredItem key={item.id} text={item.text} given={answerText(answer?.answers[item.id])} />
    ))}
  </ul>
);

interface QuestionCardProps {
  question: HarnessQuestion;
  // answer given means the card is read-only and shows it; no onSubmit means read-only without one.
  answer?: QuestionAnswer | undefined;
  onSubmit?: ((answers: QuestionAnswers) => void) | undefined;
  pending?: boolean;
  className?: string;
  // The answer can only be picked among the options.
  pickOnly?: boolean;
}

interface QuestionStepsProps extends QuestionCardProps {
  docked: boolean;
}

// A new question remounts the steps, so a step index left over from a longer one never points past its end. An open
// one moves into the thread's composer dock when there is one; answered, it stays in the transcript.
export const QuestionCard = (props: QuestionCardProps) => {
  const dock = useQuestionDock();
  const docked = dock !== null && props.answer === undefined && props.onSubmit !== undefined;
  const card = <QuestionSteps key={props.question.request_id} {...props} docked={docked} />;
  return (
    <>
      {dock && docked && createPortal(card, dock)}
      {!docked && card}
    </>
  );
};

// A stepped questionnaire: one question at a time, number keys pick, Enter confirms, the last step sends.
const QuestionSteps = ({ question, answer, onSubmit, pending = false, className, docked, pickOnly = false }: QuestionStepsProps) => {
  const [index, setIndex] = useState(0);
  const [drafts, setDrafts] = useState<QuestionAnswers>({});
  const items = question.questions;
  const item = items[index];
  const draft = item ? drafts[item.id] : undefined;
  const isLast = index >= items.length - 1;
  const canAdvance = hasAnswer(draft) && !pending;
  const readOnly = answer !== undefined || onSubmit === undefined;

  const setDraft = (value: AnswerValue) => {
    if (item) setDrafts((d) => ({ ...d, [item.id]: value }));
  };

  const advance = () => {
    if (!canAdvance) return;
    if (!isLast) {
      setIndex(index + 1);
      return;
    }
    onSubmit?.(drafts);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (!item || readOnly || isComposing(e)) return;
    if (e.key === "Enter") {
      // On Back or Next, Enter is that button's own press.
      if (e.target instanceof HTMLElement && e.target.closest("[data-slot=button]")) return;
      e.preventDefault();
      advance();
      return;
    }
    if (e.target instanceof HTMLInputElement && e.target.type === "text") return;
    const n = Number(e.key);
    const option = Number.isInteger(n) && n >= 1 && n <= 9 ? item.options[n - 1] : undefined;
    if (!option) return;
    e.preventDefault();
    setDraft(toggleOption(item, draft, optionValue(option)));
  };

  return (
    <div
      role="group"
      aria-label="Question from the Agent"
      tabIndex={0}
      onKeyDown={onKeyDown}
      // Docked, it sits flush on the composer's frame, the two reading as one field.
      className={cn(
        "rounded-lg border border-border bg-card p-3 outline-none",
        className,
        docked && "max-w-none rounded-b-none border-input border-b-0 focus-visible:border-ring/60",
      )}
    >
      {readOnly && <QuestionAnsweredList question={question} answer={answer} />}
      {!readOnly && item && (
        <div>
          <p className="font-mono text-xs text-info">
            Question {index + 1} of {items.length}
          </p>
          <h4 className="mt-1 text-sm font-medium text-balance">{item.text}</h4>
          <QuestionStep item={item} idPrefix={`question-${index}`} draft={draft} onDraft={setDraft} pickOnly={pickOnly} />
        </div>
      )}
      {!readOnly && item && (
        <div className="mt-3 flex items-center justify-end gap-2">
          {index > 0 && (
            <Button variant="ghost" size="sm" onClick={() => setIndex(index - 1)}>
              Back
            </Button>
          )}
          <Button size="sm" disabled={!canAdvance} onClick={advance}>
            {isLast ? "Send answer" : "Next"}
          </Button>
        </div>
      )}
    </div>
  );
};
