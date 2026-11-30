import { LockIcon } from "lucide-react";

import { Checkbox } from "@/components/ui/checkbox";
import { microheaderClass } from "@/components/Microheader";
import { EmptyRow } from "@/components/EmptyRow";
import type { Memory } from "@/models/Memory";

interface MemoryPickRowProps {
  memory: Memory;
  checked: boolean;
  onToggle: () => void;
}

// A required memory is ticked and locked: the run hands it to the agent whether or not the caller asks.
const MemoryPickRow = ({ memory, checked, onToggle }: MemoryPickRowProps) => (
  <label className="flex cursor-pointer items-start gap-3 border-b border-border px-3 py-2 last:border-b-0 hover:bg-accent">
    <Checkbox
      checked={checked}
      disabled={memory.always_included}
      onCheckedChange={onToggle}
      className="mt-0.5"
      aria-label={memory.title}
    />
    <span className="min-w-0 flex-1">
      <span className="flex items-center gap-1.5 text-sm font-medium">
        {memory.title}
        {memory.always_included && <LockIcon className="size-3 text-muted-foreground" role="img" aria-label="Always included" />}
      </span>
      {memory.when_to_use !== "" && (
        <span className="block truncate font-mono text-xs text-muted-foreground" title={memory.when_to_use}>
          {memory.when_to_use}
        </span>
      )}
    </span>
  </label>
);

interface MemoryPickSectionProps {
  title: string;
  emptyMessage: string;
  memories: Memory[];
  selected: string[];
  onToggle: (id: string) => void;
}

export const MemoryPickSection = ({ title, emptyMessage, memories, selected, onToggle }: MemoryPickSectionProps) => (
  <section className="space-y-2">
    <h3 className={microheaderClass}>{title}</h3>
    {memories.length === 0 && <EmptyRow className="py-3">{emptyMessage}</EmptyRow>}
    {memories.length > 0 && (
      <div className="max-h-72 overflow-y-auto overscroll-contain rounded-md border border-border">
        {memories.map((memory) => (
          <MemoryPickRow
            key={memory.id}
            memory={memory}
            checked={memory.always_included || selected.includes(memory.id)}
            onToggle={() => onToggle(memory.id)}
          />
        ))}
      </div>
    )}
  </section>
);
