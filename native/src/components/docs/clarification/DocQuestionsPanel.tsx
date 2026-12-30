import { View } from "react-native";

import { ClarificationRoundsFeed } from "@/components/docs/clarification/ClarificationRoundsFeed";
import { ClarificationStatusLine } from "@/components/docs/clarification/ClarificationStatusLine";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Skeleton } from "@/components/Skeleton";
import { useFetchDocClarification } from "@/hooks/DocHooks";
import type { Doc } from "@/models/Doc";

interface DocQuestionsPanelProps {
  doc: Doc;
}

// The Questions side, in the body's place; a locked doc still takes answers, and a reader sees them read-only.
export const DocQuestionsPanel = ({ doc }: DocQuestionsPanelProps) => {
  const { data: clarification, error, isPending } = useFetchDocClarification(doc.id);
  return (
    <View className="px-4">
      {isPending && <Skeleton message="Loading the questions" rows={5} mark={24} className="px-1" />}
      {error && <ErrorDisplay error={error} className="px-1" />}
      {clarification && (
        <View>
          <ClarificationStatusLine clarification={clarification} locked={doc.locked} />
          <ClarificationRoundsFeed clarification={clarification} readOnly={!clarification.can_answer} />
        </View>
      )}
    </View>
  );
};
