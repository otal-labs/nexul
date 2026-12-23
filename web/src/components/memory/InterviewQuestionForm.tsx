import { useMemo } from "react";

import { InterviewDraftFrom } from "@/components/memory/InterviewDraftFrom";
import { QuestionForm } from "@/components/questions/QuestionForm";
import { useSaveInterviewAnswer } from "@/hooks/MemoryHooks";
import { recommendedDraft, SKIPPED_ANSWER, type InterviewRow } from "@/models/InterviewAnswer";
import { useChatDraftStore } from "@/stores/chatDraftStore";
import type { AnswerValue } from "@nexul/client-core/question";

interface InterviewQuestionFormProps {
  row: InterviewRow;
  projectId: string;
  progress: string;
  prevKey: string | null;
  nextKey: string | null;
  onMove: (key: string | null) => void;
  // Given, the answer joins the run's live round instead of being saved, and returns the row to open next.
  onAnswer?: ((value: AnswerValue) => string | null) | undefined;
  pending?: boolean;
  // A follow-up of somebody else's run, which takes a teammate's pick but not their own words.
  pickOnly?: boolean;
}

// The interview's open row: a drafted question opens on the draft with where it came from, so Next confirms it;
// otherwise its (Recommended) options are picked up front. Next and Skip save, or join the live round.
export const InterviewQuestionForm = ({ row, projectId, progress, prevKey, nextKey, onMove, onAnswer, pending = false, pickOnly = false }: InterviewQuestionFormProps) => {
  const save = useSaveInterviewAnswer();
  const proposed = row.draft?.state === "open" ? row.draft.value : undefined;

  // An answer can take a while to write, so it waits with the chat's unsent messages while its page is left.
  const draftKey = `answer:${projectId}:${row.round}:${row.item.text}`;
  const kept = useChatDraftStore((s) => s.drafts[draftKey]);
  const setKept = useChatDraftStore((s) => s.setDraft);
  const edited = useMemo(() => (kept ? (JSON.parse(kept) as AnswerValue) : undefined), [kept]);

  const submit = (value: AnswerValue | null) => {
    if (onAnswer) {
      setKept(draftKey, "");
      onMove(onAnswer(value ?? { text: SKIPPED_ANSWER }));
      return;
    }
    const input = {
      project_id: projectId,
      round: row.round,
      question: row.item.text,
      selected: value?.selected ?? [],
      text: value?.text ?? "",
      skip: value === null,
    };
    // Not mutate's own onSuccess, which is dropped once the form is gone: the saved answer would come back as a draft.
    void save.mutateAsync(input).then(
      () => {
        setKept(draftKey, "");
        onMove(nextKey);
      },
      () => undefined,
    );
  };

  return (
    <QuestionForm
      row={row}
      edited={edited}
      onEdited={(value) => setKept(draftKey, JSON.stringify(value))}
      progress={progress}
      whyLabel="Why I'm asking:"
      initialDraft={proposed ?? recommendedDraft(row.item)}
      onBack={prevKey !== null ? () => onMove(prevKey) : undefined}
      onSubmit={submit}
      busy={save.isPending || pending}
      drafted={proposed}
      note={row.draft && <InterviewDraftFrom draft={row.draft} label="Drafted from" />}
      multiline
      pickOnly={pickOnly}
    />
  );
};
