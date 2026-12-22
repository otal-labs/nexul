import { ChevronRight } from "lucide-react";

import { WizardCardList, wizardCardClass } from "@/components/wizard/WizardCardList";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import type { ServiceTemplate } from "@/models/ServiceTemplate";
import { cn } from "@/lib/utils";

interface TemplatePickStepProps {
  templates: ServiceTemplate[];
  onPick: (id: string) => void;
  // The other kind of template: a repository of the team's own code.
  onOwnCode: () => void;
  onBack: () => void;
}

export const TemplatePickStep = ({ templates, onPick, onOwnCode, onBack }: TemplatePickStepProps) => (
  <div>
    <WizardCardList aria-label="Templates">
      <li>
        <button type="button" onClick={onOwnCode} className={cn(wizardCardClass, "flex w-full items-center gap-3 px-4 py-3 text-left")}>
          <span className="min-w-0 flex-1">
            <span className="block text-sm font-medium">Your own code</span>
            <span className="block text-sm text-pretty text-muted-foreground">A new repository from a template repository on GitHub, with its stack and hostname.</span>
          </span>
          <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden />
        </button>
      </li>
      {templates.map((template) => (
        <li key={template.id}>
          <button type="button" onClick={() => onPick(template.id)} className={cn(wizardCardClass, "flex w-full items-center gap-3 px-4 py-3 text-left")}>
            <span className="min-w-0 flex-1">
              <span className="block text-sm font-medium">{template.title}</span>
              <span className="block text-sm text-pretty text-muted-foreground">{template.description}</span>
            </span>
            <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden />
          </button>
        </li>
      ))}
    </WizardCardList>
    <WizardFooter onBack={onBack} />
  </div>
);
