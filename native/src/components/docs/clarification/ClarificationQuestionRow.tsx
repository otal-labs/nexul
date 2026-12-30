import { questionRow, type ClarificationQuestion } from "@nexul/client-core/clarification";
import { answerLine, rowStatus, type ChecklistRowStatus } from "@nexul/client-core/questionChecklist";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { CheckBold, MinusBold } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { cn } from "@/lib/utils";

interface ClarificationQuestionRowProps {
  question: ClarificationQuestion;
  number: number;
  open: boolean;
  readOnly: boolean;
  onToggle: () => void;
  // The question form, shown under the title while the row is open.
  children: ReactNode;
}

const Marker = ({ status, open, number }: { status: ChecklistRowStatus; open: boolean; number: number }) => (
  <View
    className={cn(
      "-mt-px min-h-6 min-w-6 items-center justify-center rounded-full px-1",
      open && "bg-foreground",
      !open && status === "answered" && "bg-success",
      !open && status !== "answered" && "bg-secondary",
    )}
  >
    {!open && status === "answered" && <Icon as={CheckBold} size={14} className="text-background" />}
    {!open && status === "skipped" && <Icon as={MinusBold} size={14} className="text-muted-foreground" />}
    {(open || status === "pending") && <Text className={cn("text-micro font-medium tabular-nums", open ? "text-background" : "text-muted-foreground")}>{number}</Text>}
  </View>
);

const STATUS_LABEL: Record<ChecklistRowStatus, string> = { answered: "Answered", skipped: "Skipped", pending: "Not answered" };

// One question as a row: its marker, the question, and its answer on as many lines as it needs; the open row holds the form under it.
export const ClarificationQuestionRow = ({ question, number, open, readOnly, onToggle, children }: ClarificationQuestionRowProps) => {
  const row = questionRow(question);
  const status = rowStatus(row);
  return (
    <View>
      <Pressable
        role="button"
        aria-expanded={open}
        aria-label={`${STATUS_LABEL[status]}: ${question.question}`}
        disabled={readOnly}
        onPress={onToggle}
        className="min-h-12 flex-row items-start gap-3 px-4 py-3 active:bg-accent"
      >
        <Marker status={status} open={open} number={number} />
        <View className="min-w-0 flex-1">
          <Text className={cn("text-body", open ? "font-medium" : "text-soft-foreground")}>{question.question}</Text>
          {!open && status === "answered" && <Text className="mt-0.5 text-label text-muted-foreground">{answerLine(row.answer)}</Text>}
          {!open && status === "skipped" && <Text className="mt-0.5 text-label text-muted-foreground">Skipped</Text>}
        </View>
      </Pressable>
      {open && children}
    </View>
  );
};
