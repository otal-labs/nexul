import { StatusKind } from "@nexul/client-core/boardStage";
import { useCSSVariable } from "uniwind";

import { StatusBacklog, StatusDone, StatusProgress, StatusReview, StatusTesting, type Glyph } from "@/components/ui/glyphs";

const MARKS: Record<StatusKind, { icon: Glyph; ink: string }> = {
  [StatusKind.Backlog]: { icon: StatusBacklog, ink: "--color-muted-foreground" },
  [StatusKind.Progress]: { icon: StatusProgress, ink: "--color-info" },
  [StatusKind.Review]: { icon: StatusReview, ink: "--color-warning-mark" },
  [StatusKind.Testing]: { icon: StatusTesting, ink: "--color-merged" },
  [StatusKind.Done]: { icon: StatusDone, ink: "--color-success" },
};

// Where a ticket stands, as a ring that fills up; the hues are the web board's.
export const StatusGlyph = ({ kind, size = 18 }: { kind: StatusKind; size?: number }) => {
  const mark = MARKS[kind] ?? MARKS[StatusKind.Backlog];
  const [ink] = useCSSVariable([mark.ink]);
  const Icon = mark.icon;
  return <Icon size={size} color={String(ink)} />;
};
