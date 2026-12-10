import { cn } from "@/lib/utils";
import type { CheckResult } from "@/models/StackCheck";

const tick: Record<CheckResult["status"], string> = {
  up: "bg-success",
  down: "bg-destructive",
  unreachable: "bg-destructive",
  pending: "bg-muted-foreground/40",
};

// The newest results oldest first, one tick each; the count in words is the strip's name for a screen reader.
export const CheckHistory = ({ history }: { history: CheckResult[] }) => {
  const failed = history.filter((r) => r.status !== "up").length;
  return (
    <span role="img" aria-label={`Last ${history.length} results: ${history.length - failed} passed, ${failed} failed`} className="flex h-3 items-stretch gap-px">
      {history.map((r) => (
        <span key={r.at} className={cn("w-[3px] rounded-[1px]", tick[r.status])} />
      ))}
    </span>
  );
};
