import { InlineSelect } from "@/components/autoplay/ComposerControls";
import { microheaderClass } from "@/components/Microheader";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import type { PlayInput } from "@nexul/client-core/plays";

interface PlayRunInputsSectionProps {
  inputs: PlayInput[];
  values: Record<string, string>;
  onChange: (name: string, value: string) => void;
}

// The values the play asks for, one field per input, typed as the play declares them (ADR 0293).
export const PlayRunInputsSection = ({ inputs, values, onChange }: PlayRunInputsSectionProps) => (
  <section className="space-y-2">
    <h3 className={microheaderClass}>Inputs</h3>
    <div className="space-y-2">
      {inputs.map((input) => {
        const id = `play-input-${input.name}`;
        const value = values[input.name] ?? "";
        return (
          <div key={input.name} className="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)] items-center gap-3">
            <label htmlFor={id} className="technical truncate text-sm">
              {input.name}
              {input.required && <span className="text-muted-foreground"> · required</span>}
            </label>
            {input.type === "boolean" && (
              <Switch id={id} aria-label={input.name} checked={value === "true"} onCheckedChange={(on) => onChange(input.name, String(on))} />
            )}
            {input.type === "choice" && (
              <InlineSelect
                label={input.name}
                value={value}
                placeholder="Pick one"
                options={(input.options ?? []).map((option) => ({ value: option, label: option }))}
                onChange={(next) => onChange(input.name, next)}
              />
            )}
            {(input.type === "text" || input.type === "number") && (
              <Input
                id={id}
                type={input.type === "number" ? "number" : "text"}
                inputMode={input.type === "number" ? "decimal" : undefined}
                value={value}
                onChange={(e) => onChange(input.name, e.target.value)}
                className="h-8"
              />
            )}
          </div>
        );
      })}
    </div>
  </section>
);
