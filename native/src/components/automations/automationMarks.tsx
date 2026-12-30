import type { AutomationRunOutcome } from "@nexul/client-core/automationRun";

import { CircleCheck, CircleX, type Glyph, Skull } from "@/components/ui/glyphs";

// The web's mark per outcome: a check, a cross, or a skull for a crash.
export const outcomeMark: Record<AutomationRunOutcome, { icon: Glyph; className: string }> = {
  success: { icon: CircleCheck, className: "text-success" },
  failure: { icon: CircleX, className: "text-destructive" },
  crash: { icon: Skull, className: "text-destructive" },
};
