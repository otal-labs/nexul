import { microheaderClass } from "@/components/Microheader";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { MAX_ATTEMPTS } from "@/models/Attempts";

interface AttemptsPickSectionProps {
  value: number;
  onChange: (attempts: number) => void;
}

// How many separate tries at the ticket this press starts, and what that spends, said before the press (ADR 0402).
export const AttemptsPickSection = ({ value, onChange }: AttemptsPickSectionProps) => (
  <section className="space-y-2">
    <h3 className={microheaderClass}>Attempts</h3>
    <div className="flex flex-wrap items-center gap-3">
      <ToggleGroup type="single" variant="segmented" size="sm" aria-label="Attempts" value={String(value)} onValueChange={(v) => v && onChange(Number(v))}>
        {Array.from({ length: MAX_ATTEMPTS }, (_, i) => String(i + 1)).map((n) => (
          <ToggleGroupItem key={n} value={n} aria-label={`${n} ${n === "1" ? "attempt" : "attempts"}`} className="min-w-9 font-mono">
            {n}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {value > 1 && (
        <p className="min-w-0 flex-1 text-xs text-muted-foreground">
          Starts {value} full runs on your computers and tokens, one after another. You keep one.
        </p>
      )}
    </div>
  </section>
);
