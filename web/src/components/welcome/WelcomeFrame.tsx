import { WelcomeRail } from "@/components/welcome/WelcomeRail";
import { WelcomeStepPanel } from "@/components/welcome/WelcomeStepPanel";
import { WizardExit } from "@/components/wizard/WizardExit";
import { WizardShell } from "@/components/wizard/WizardShell";
import { useWelcomeFlow } from "@/hooks/useWelcomeFlow";

export const WelcomeFrame = () => {
  const { leave, leaving } = useWelcomeFlow();
  return (
    <WizardShell
      rail={<WelcomeRail />}
      exit={<WizardExit loading={leaving} onClick={() => leave("/")}>Finish later</WizardExit>}
    >
      <WelcomeStepPanel />
    </WizardShell>
  );
};
