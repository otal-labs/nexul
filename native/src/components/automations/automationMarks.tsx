import type { AutomationRunOutcome } from "@nexul/client-core/automationRun";

import { StatusDone, StatusCancelled, type Glyph, Skull } from "@/components/ui/glyphs";

// The web's mark per outcome: a check, a cross, or a skull for a crash.
export const outcomeMark: Record<AutomationRunOutcome, { icon: Glyph; className: string }> = {
  success: { icon: StatusDone, className: "text-success" },
  failure: { icon: StatusCancelled, className: "text-destructive" },
  crash: { icon: Skull, className: "text-destructive" },
};
