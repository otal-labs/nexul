import { WizardRail } from "@/components/wizard/WizardRail";
import { WizardRailRow } from "@/components/wizard/WizardRailRow";
import type { WizardRailMark } from "@/models/WizardRail";

const STAGES = ["Template", "Settings", "Review", "Make"];

interface NewServiceRailProps {
  // The template's owner/name, once picked.
  template: string | null;
  // Which stage is open, from 0; past the last one, everything is made.
  stage: number;
  // Goes back to a stage passed already; a run that has started can't be gone back from.
  onOpen?: ((stage: number) => void) | undefined;
}

const markOf = (index: number, stage: number): WizardRailMark => {
  if (index < stage) return "done";
  return index === stage ? "current" : "left";
};

export const NewServiceRail = ({ template, stage, onOpen }: NewServiceRailProps) => (
  <WizardRail ariaLabel="New service steps" label="New service" name={template} done={stage} total={STAGES.length}>
    {STAGES.map((label, i) => (
      <WizardRailRow
        key={label}
        label={label}
        mark={markOf(i, stage)}
        ordinal={`0${i + 1}`}
        onOpen={onOpen && i < stage ? () => onOpen(i) : undefined}
        last={i === STAGES.length - 1}
      />
    ))}
  </WizardRail>
);
