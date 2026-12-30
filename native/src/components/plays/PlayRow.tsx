import { useRouter } from "expo-router";
import { memo } from "react";
import { View } from "react-native";

import { healthFigures } from "@nexul/client-core/plays";

import { Disc } from "@/components/Disc";
import { PlayEnabledSwitch } from "@/components/plays/PlayEnabledSwitch";
import { Row } from "@/components/Row";
import { FileText, Layers, MessagesSquare, Ticket, type Glyph } from "@/components/ui/glyphs";
import type { PlayType, WorkspacePlay } from "@/models/Play";

const PLAY_ICON: Record<PlayType, Glyph> = { ticket: Ticket, doc: FileText, interview: MessagesSquare, stack: Layers };

// What it runs on, its name, and a second line only when something is off: an answer it waits for, or runs that failed.
export const PlayRow = memo(({ play }: { play: WorkspacePlay }) => {
  const router = useRouter();
  // The last figure is the week's count, which every play has.
  const off = healthFigures({ ...play, running: 0 }).slice(0, -1).map((figure) => figure.text).join(" · ");
  return (
    <View className="flex-row items-center">
      <Row
        className="flex-1"
        quiet={!play.enabled}
        leading={<Disc icon={PLAY_ICON[play.type]} size={32} className={play.enabled ? undefined : "opacity-60"} />}
        title={play.label}
        sub={off || undefined}
        aria-label={[play.label, off].filter(Boolean).join(", ")}
        onPress={() => router.push(`/more/plays/${play.id}`)}
      />
      <View className="pr-5">
        <PlayEnabledSwitch play={play} />
      </View>
    </View>
  );
});
PlayRow.displayName = "PlayRow";
