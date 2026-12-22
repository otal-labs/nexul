import { WizardStepTitle } from "@/components/wizard/WizardStepTitle";

interface WizardStepHeaderProps {
  title: string;
  lead?: string | undefined;
}

// Every wizard step opens the same way: its own question as a display title, then one muted line.
export const WizardStepHeader = ({ title, lead }: WizardStepHeaderProps) => (
  <>
    <WizardStepTitle title={title} />
    {lead && <p className="mt-2 max-w-[56ch] text-muted-foreground">{lead}</p>}
  </>
);
