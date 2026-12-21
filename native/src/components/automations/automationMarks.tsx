import type { AutomationRunOutcome } from "@nexul/client-core/automationRun";
import CircleCheck from "lucide-react-native/icons/circle-check";
import CircleX from "lucide-react-native/icons/circle-x";
import Skull from "lucide-react-native/icons/skull";
import type { LucideIcon } from "lucide-react-native";

// The web's mark per outcome: a check, a cross, or a skull for a crash.
export const outcomeMark: Record<AutomationRunOutcome, { icon: LucideIcon; className: string }> = {
  success: { icon: CircleCheck, className: "text-success" },
  failure: { icon: CircleX, className: "text-destructive" },
  crash: { icon: Skull, className: "text-destructive" },
};
