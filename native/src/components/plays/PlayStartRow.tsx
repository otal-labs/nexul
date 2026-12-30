import { useRouter } from "expo-router";

import { ActionButton } from "@/components/action/ActionButton";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { runSheetRoute, type ListedPlay } from "@/models/Play";

interface PlayStartRowProps {
  play: ListedPlay;
  docId: string;
  projectId: string;
}

// A play this doc offers, with Run opening the sheet that asks for this run's inputs and instructions.
export const PlayStartRow = ({ play, docId, projectId }: PlayStartRowProps) => {
  const router = useRouter();
  return (
    <Row
      inset
      title={play.label}
      sub={
        play.description !== "" && (
          <Text numberOfLines={2} className="text-row text-muted-foreground">
            {play.description}
          </Text>
        )
      }
      trailing={
        <ActionButton
          permission="plays:run"
          projectId={projectId}
          verb="run plays"
          name={`Run ${play.label}`}
          aria-label={`Run ${play.label}`}
          variant="outline"
          size="sm"
          hitSlop={4}
          onPress={() => router.push(runSheetRoute("more", play, { type: "doc", id: docId, projectId, stage: undefined }))}
        >
          <Text>Run</Text>
        </ActionButton>
      }
    />
  );
};
