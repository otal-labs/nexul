import { personLabel } from "@nexul/client-core/person";

import { InlineNotice } from "@/components/InlineNotice";
import { Button } from "@/components/ui/button";
import { usePerson } from "@/hooks/PeopleHooks";
import type { Memory } from "@/models/Memory";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface MemoryBehindNoticeProps {
  memory: Memory;
  base: number;
  saving: boolean;
  onLoadTheirs: () => void;
  onSaveMine: () => void;
}

// Warns, never blocks: the person reads who saved and when, then keeps theirs or takes the newer one.
export const MemoryBehindNotice = ({ memory, base, saving, onLoadTheirs, onSaveMine }: MemoryBehindNoticeProps) => {
  const saver = usePerson(memory.updated_by);
  return (
    <InlineNotice tone="warning" title={`${personLabel(saver)} saved version ${memory.version} ${formatRelativeTime(memory.updated_at)}`}>
      <p>Your edits started from version {base}.</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <Button size="sm" variant="outline" className="h-7" onClick={onLoadTheirs}>
          Load theirs
        </Button>
        <Button size="sm" variant="outline" className="h-7" loading={saving} onClick={onSaveMine}>
          Save mine
        </Button>
      </div>
    </InlineNotice>
  );
};
