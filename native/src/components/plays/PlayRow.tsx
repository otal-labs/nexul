import { useRouter } from "expo-router";
import { memo } from "react";

import { healthFigures } from "@nexul/client-core/plays";

import { Disc, type Tone } from "@/components/Disc";
import { Row } from "@/components/Row";
import { FileText, Layers, MessagesSquare, Ticket, type Glyph } from "@/components/ui/glyphs";
import { When } from "@/components/When";
import type { PlayType, WorkspacePlay } from "@/models/Play";

const PLAY_ICON: Record<PlayType, Glyph> = { ticket: Ticket, doc: FileText, interview: MessagesSquare, stack: Layers };

const PLAY_TONE: Record<PlayType, Tone> = { ticket: "info", doc: "merged", interview: "warning", stack: "success" };

// What it runs on, its name, and under it what is off, or what it does; whether it is on is switched on its own page.
export const PlayRow = memo(({ play }: { play: WorkspacePlay }) => {
  const router = useRouter();
  // The last figure is the week's count, which every play has.
  const off = healthFigures({ ...play, running: 0 }).slice(0, -1).map((figure) => figure.text).join(" · ");
  return (
    <Row
      quiet={!play.enabled}
      leading={<Disc icon={PLAY_ICON[play.type]} tone={play.enabled ? PLAY_TONE[play.type] : "muted"} />}
      title={play.label}
      sub={off || play.description}
      trailing={play.enabled ? play.last_run && <When iso={play.last_run.started_at} /> : "Off"}
      aria-label={[play.label, off, !play.enabled && "off"].filter(Boolean).join(", ")}
      onPress={() => router.push(`/more/plays/${play.id}`)}
    />
  );
});
PlayRow.displayName = "PlayRow";
