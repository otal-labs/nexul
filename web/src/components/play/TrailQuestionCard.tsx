import { QuestionCard } from "@/components/play/QuestionCard";
import { useCanActOnTrail } from "@/hooks/useCanActOnTrail";
import { useFetchMe } from "@/hooks/AuthHooks";
import { useAnswerTrail, useFetchTrail, useLiveTeammatesSteer, useLiveTrailQuestion, useLiveTrailState } from "@/hooks/TrailHooks";
import type { Trail } from "@/models/Trail";

// Mirrors the server's rule: a teammate's own words reach the run only while its starter lets teammates steer it.
const PICK_ONLY = "To type an answer of your own, ask whoever started the run to turn on Teammates can steer.";

interface TrailQuestionBodyProps {
  trail: Trail;
}

// Interactive while the run waits on the starter; afterwards it shows the answer that was given. The thread renders
// it straight from its trail list, so a play's question there is answered on the trail and the run resumes.
export const TrailQuestionBody = ({ trail }: TrailQuestionBodyProps) => {
  const state = useLiveTrailState(trail);
  const question = useLiveTrailQuestion(trail);
  const answerTrail = useAnswerTrail();
  const canAnswer = useCanActOnTrail(trail);
  const { data: me } = useFetchMe();
  const mayType = useLiveTeammatesSteer(trail) || me?.user.id === trail.starter_id;
  if (question === null) return null;
  const waiting = state === "waiting" && question.answer === undefined && canAnswer;
  return (
    <QuestionCard
      question={question}
      answer={question.answer}
      onSubmit={waiting ? (answers) => answerTrail.mutate({ trailId: trail.id, requestId: question.request_id, answers }) : undefined}
      pending={answerTrail.isPending}
      pickOnly={mayType ? undefined : PICK_ONLY}
    />
  );
};

interface TrailQuestionCardProps {
  trailId: string;
}

// The card reads its trail from the cache the dialog already filled; nothing is handed down.
export const TrailQuestionCard = ({ trailId }: TrailQuestionCardProps) => {
  const { data: trail } = useFetchTrail(trailId);
  if (!trail) return null;
  return <TrailQuestionBody trail={trail} />;
};
