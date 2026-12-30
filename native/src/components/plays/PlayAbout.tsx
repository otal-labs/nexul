import { View } from "react-native";

import type { StatusKind } from "@nexul/client-core/boardStage";
import { healthFigures, PLAY_STAGE_LABELS, PLAY_TOOLSET_LABELS } from "@nexul/client-core/plays";

import { TicketFold } from "@/components/board/TicketFold";
import { Chip, ChipWell } from "@/components/Chip";
import { AutoPlaysSection } from "@/components/plays/AutoPlaysSection";
import { PlayEnabledSwitch } from "@/components/plays/PlayEnabledSwitch";
import { PlayRunStatsSection } from "@/components/plays/PlayRunStatsSection";
import { TimeAgo } from "@/components/RelativeTime";
import { Row } from "@/components/Row";
import { RecordTitle } from "@/components/screen/RecordTitle";
import { StatusGlyph } from "@/components/StatusGlyph";
import { Activity, CircleAlert, CirclePlay, CircleQuestionMark, History, Wrench, Zap, type Glyph } from "@/components/ui/glyphs";
import { Icon } from "@/components/ui/icon";
import { Text } from "@/components/ui/text";
import { Well } from "@/components/Well";
import { useAreaAccess } from "@/hooks/WorkspaceHooks";
import { cn } from "@/lib/utils";
import type { WorkspacePlay } from "@/models/Play";

const TYPE_LABELS = { ticket: "Ticket play", doc: "Doc play", interview: "Interview play", stack: "Stack play" } as const;

const FIGURE_MARK: Record<string, { icon: Glyph; ink: string }> = {
  running: { icon: CirclePlay, ink: "text-muted-foreground" },
  waiting: { icon: CircleQuestionMark, ink: "text-brand" },
  failed: { icon: CircleAlert, ink: "text-destructive" },
};

// Where it shows, what it may do in Nexul when that is less than everything, and how its runs have gone, busiest first.
const PlayChips = ({ play }: { play: WorkspacePlay }) => (
  <ChipWell>
    {play.type === "ticket" && play.show_when_stage && (
      <Chip
        leading={<StatusGlyph kind={play.show_when_stage as StatusKind} size={16} />}
        label={PLAY_STAGE_LABELS[play.show_when_stage]}
        aria-label={`Shows on ${PLAY_STAGE_LABELS[play.show_when_stage]}`}
      />
    )}
    {play.toolset && play.toolset !== "full" && (
      <Chip
        leading={<Icon as={Wrench} className="size-4 text-muted-foreground" />}
        label={PLAY_TOOLSET_LABELS[play.toolset]}
        aria-label={`Nexul tools, ${PLAY_TOOLSET_LABELS[play.toolset]}`}
      />
    )}
    {!play.last_run && <Chip label="Not run yet" />}
    {play.last_run &&
      healthFigures(play).map(({ state, text }) => {
        const mark = state && FIGURE_MARK[state];
        return <Chip key={text} leading={mark && <Icon as={mark.icon} className={cn("size-4", mark.ink)} />} label={text} />;
      })}
    {play.last_run && play.running === 0 && (
      <Chip leading={<Icon as={History} className="size-4 text-muted-foreground" />}>
        <Text className="text-label font-medium">
          Last run <TimeAgo iso={play.last_run.started_at} />
        </Text>
      </Chip>
    )}
  </ChipWell>
);

// What the play is, whether it is on, and, folded until they are asked for, what starts it by itself and how its runs went.
export const PlayAbout = ({ play }: { play: WorkspacePlay }) => {
  const readsAutoPlays = useAreaAccess()?.("autoPlays") === true;
  const on = play.auto_plays_on ?? 0;
  return (
    <>
      <RecordTitle eyebrow={TYPE_LABELS[play.type]} title={play.label} className="pb-3" />
      {play.description !== "" && <Text className="px-5 pb-4 text-body text-soft-foreground">{play.description}</Text>}
      <PlayChips play={play} />
      <Well className="mx-4 mt-3.5">
        <Row inset title="Enabled" trailing={<PlayEnabledSwitch play={play} />} />
        {play.type !== "interview" && readsAutoPlays && (
          <TicketFold title="Auto plays" sub={on > 0 ? `${on} on` : undefined} leading={<Icon as={Zap} className="size-5 text-soft-foreground" />}>
            <AutoPlaysSection play={play} />
          </TicketFold>
        )}
        <TicketFold title="How runs went" leading={<Icon as={Activity} className="size-5 text-soft-foreground" />}>
          <PlayRunStatsSection workspaceId={play.workspace_id} playId={play.id} />
        </TicketFold>
      </Well>
      <View className="h-3.5" />
    </>
  );
};
