import { useEffect, useRef } from "react";

import { displayTitleClass } from "@/components/PageHeader";
import { cn } from "@/lib/utils";

interface WizardStepTitleProps {
  title: string;
}

// A step's question. The button that led here left with the step before, so the title takes the keyboard, unless a field of the step did.
export const WizardStepTitle = ({ title }: WizardStepTitleProps) => {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (document.activeElement === document.body) heading.current?.focus();
  }, [title]);
  return (
    <h1 ref={heading} tabIndex={-1} className={cn(displayTitleClass, "quiet-focus text-headline")}>
      {title}
    </h1>
  );
};
