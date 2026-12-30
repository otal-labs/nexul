import type { EmbedTone } from "@nexul/client-core/embed";

import { CircleAlert, CircleCheck, CircleDot, CircleX, type Glyph } from "@/components/ui/glyphs";

export const toneBg: Record<EmbedTone, string> = {
  success: "bg-success",
  warning: "bg-warning-mark",
  destructive: "bg-destructive",
  info: "bg-info",
};

export const toneVar: Record<EmbedTone, string> = {
  success: "--color-success",
  warning: "--color-warning",
  destructive: "--color-destructive",
  info: "--color-info",
};

export const toneIcon: Record<EmbedTone, Glyph> = {
  success: CircleCheck,
  warning: CircleAlert,
  destructive: CircleX,
  info: CircleDot,
};
