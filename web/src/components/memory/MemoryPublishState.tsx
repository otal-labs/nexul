import { memoryPublishState } from "@nexul/client-core/memoryPublish";

import { cn } from "@/lib/utils";
import type { Memory } from "@/models/Memory";

interface MemoryPublishStateProps {
  memory: Memory;
  className?: string;
}

// Status is a dot in its own hue beside plain text: amber while agents read something other than the saved text.
export const MemoryPublishState = ({ memory, className }: MemoryPublishStateProps) => {
  const { label, waiting } = memoryPublishState(memory);
  return (
    <span data-testid="memory-publish-state" className={cn("inline-flex items-center gap-1.5 text-row text-muted-foreground", className)}>
      <span className={cn("size-1.5 shrink-0 rounded-full", waiting ? "bg-warning" : "bg-success")} aria-hidden />
      {label}
    </span>
  );
};
