import { WizardRail } from "@/components/wizard/WizardRail";
import { WizardRailRow } from "@/components/wizard/WizardRailRow";

interface TemplateRailProps {
  // The picked template's title; the first stage is done once there is one.
  picked: string | undefined;
  onPick: () => void;
}

export const TemplateRail = ({ picked, onPick }: TemplateRailProps) => (
  <WizardRail ariaLabel="Template steps" label="New service" name={picked ?? null} done={picked ? 1 : 0} total={2}>
    <WizardRailRow label="Template" mark={picked ? "done" : "current"} ordinal="01" onOpen={picked ? onPick : undefined} last={false} />
    <WizardRailRow label="Settings" mark={picked ? "current" : "left"} ordinal="02" last />
  </WizardRail>
);
