import type { ComponentProps } from "react";

import { nameMax } from "@nexul/client-core/textLimits";

import { Textarea } from "@/components/ui/textarea";
import { isComposing } from "@/lib/composing";
import { cn } from "@/lib/utils";

interface TitleTextareaProps extends Omit<ComponentProps<"textarea">, "onChange"> {
  onValueChange: (value: string) => void;
}

// A title is one logical line that wraps visually: Enter never inserts a break and pasted breaks become spaces.
export const TitleTextarea = ({ onValueChange, className, onKeyDown, ...props }: TitleTextareaProps) => (
  <Textarea
    rows={1}
    maxLength={nameMax}
    onChange={(e) => onValueChange(e.target.value.replace(/\s*[\r\n]+\s*/g, " "))}
    onKeyDown={(e) => {
      onKeyDown?.(e);
      if (e.key !== "Enter" || isComposing(e)) return;
      e.preventDefault();
      e.currentTarget.blur();
    }}
    className={cn(
      "field-sizing-content min-h-0 resize-none overflow-hidden rounded-none border-0 bg-transparent p-0 text-left font-semibold tracking-tight text-balance shadow-none dark:bg-transparent",
      className,
    )}
    {...props}
  />
);
