import { useEffect } from "react";

import type { Memory } from "@/models/Memory";
import { useMemoryDraftStore, type MemoryFields } from "@/stores/memoryDraftStore";

const fieldsOf = (m: Memory): MemoryFields => ({ title: m.title, when_to_use: m.when_to_use, body: m.body });

const differs = (fields: MemoryFields, m: Memory) => fields.title !== m.title || fields.when_to_use !== m.when_to_use || fields.body !== m.body;

// A draft that matches the stored memory is no draft, so a newer save shows as soon as it lands unless the person has edits of their own.
export const useMemoryDraft = (memory: Memory) => {
  const draft = useMemoryDraftStore((s) => s.drafts[memory.id]);
  const { setDraft, drop } = useMemoryDraftStore.getState();
  const changed = draft !== undefined && differs(draft.fields, memory);
  const fields = changed ? draft.fields : fieldsOf(memory);
  const base = changed ? draft.base : memory.version;
  // Once saved, or typed back to what is stored, it goes for good: kept, it read as an edit again at the next person's save.
  const settled = draft !== undefined && !changed;
  useEffect(() => {
    if (settled) drop(memory.id);
  }, [settled, drop, memory.id]);

  return {
    fields,
    changed,
    base,
    // Someone saved after the edit began: saving with base is refused until the person picks a side.
    behind: changed && memory.version !== base,
    edit: (patch: Partial<MemoryFields>) => {
      const kept = useMemoryDraftStore.getState().drafts[memory.id];
      const start = kept && differs(kept.fields, memory) ? kept : { base: memory.version, fields: fieldsOf(memory) };
      setDraft(memory.id, { ...start, fields: { ...start.fields, ...patch } });
    },
    discard: () => drop(memory.id),
  };
};
