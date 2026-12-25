import type { ComponentProps } from "react";

import { textMax } from "@nexul/client-core/textLimits";

import { cn } from "@/lib/utils";

export function Textarea({ className, ...props }: ComponentProps<"textarea">) {
  return (
    <textarea
      data-slot="textarea"
      maxLength={textMax}
      className={cn(
        "flex min-h-16 w-full rounded-md border border-input bg-transparent px-3 py-2 text-sm caret-brand shadow-xs outline-none transition-[color,border-color] duration-150 ease-standard selection:bg-brand/30 placeholder:text-muted-foreground hover:border-foreground/25 disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 dark:bg-input/20",
        className,
      )}
      {...props}
    />
  );
}
