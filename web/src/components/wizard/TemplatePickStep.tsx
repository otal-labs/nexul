import { ChevronRight } from "lucide-react";

import { WizardCardList, wizardCardClass } from "@/components/wizard/WizardCardList";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import type { ServiceTemplate } from "@/models/ServiceTemplate";
import { cn } from "@/lib/utils";

interface TemplatePickStepProps {
  templates: ServiceTemplate[];
  onPick: (id: string) => void;
  onBack: () => void;
}

export const TemplatePickStep = ({ templates, onPick, onBack }: TemplatePickStepProps) => (
  <div>
    <WizardCardList aria-label="Templates">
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
