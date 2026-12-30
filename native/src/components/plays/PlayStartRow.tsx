import { useRouter } from "expo-router";

import type { PlayStage } from "@nexul/client-core/plays";

import { ActionButton } from "@/components/action/ActionButton";
import { Row } from "@/components/Row";
import { Text } from "@/components/ui/text";
import { runSheetRoute, type ListedPlay, type PlayType, type RunTab } from "@/models/Play";

interface PlayStartRowProps {
  play: ListedPlay;
  targetType: PlayType;
  targetId: string;
  projectId: string;
  stage: PlayStage | undefined;
  tab: RunTab;
}

// A play this ticket or doc offers, with Run opening the sheet that asks for this run's inputs and instructions.
export const PlayStartRow = ({ play, targetType, targetId, projectId, stage, tab }: PlayStartRowProps) => {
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
          onPress={() => router.push(runSheetRoute(tab, play, { type: targetType, id: targetId, projectId, stage }))}
        >
          <Text>Run</Text>
        </ActionButton>
      }
    />
  );
};
