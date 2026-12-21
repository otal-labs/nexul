import { CheckCircle2, Skull, XCircle, type LucideIcon } from "lucide-react";

import { runOutcomeWords } from "@nexul/client-core/automationRun";

import { AutomationRunOutcome } from "@/enums/Automation";

// One mark per outcome, read by the run rows, the run dialog and the list's status mark.
export const runOutcomes: Record<AutomationRunOutcome, { icon: LucideIcon; color: string; word: string; past: string }> = {
  [AutomationRunOutcome.Success]: { icon: CheckCircle2, color: "text-success", ...runOutcomeWords.success },
  [AutomationRunOutcome.Failure]: { icon: XCircle, color: "text-destructive", ...runOutcomeWords.failure },
  [AutomationRunOutcome.Crash]: { icon: Skull, color: "text-destructive", ...runOutcomeWords.crash },
};
