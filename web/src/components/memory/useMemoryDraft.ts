import { useState } from "react";

import type { Memory } from "@/models/Memory";

export interface MemoryFields {
  title: string;
  when_to_use: string;
  body: string;
}

interface Draft {
  // The version the edit started from, sent as expected_version so a newer save refuses it.
  base: number;
  fields: MemoryFields;
}

const fieldsOf = (m: Memory): MemoryFields => ({ title: m.title, when_to_use: m.when_to_use, body: m.body });

const differs = (fields: MemoryFields, m: Memory) => fields.title !== m.title || fields.when_to_use !== m.when_to_use || fields.body !== m.body;

// A draft that matches the stored memory is no draft, so a newer save shows as soon as it lands unless the person has edits of their own.
export const useMemoryDraft = (memory: Memory) => {
  const [draft, setDraft] = useState<Draft | null>(null);
  const changed = draft !== null && differs(draft.fields, memory);
  const fields = changed ? draft.fields : fieldsOf(memory);
  const base = changed ? draft.base : memory.version;
  const edit = (patch: Partial<MemoryFields>) =>
    setDraft((d) => {
      const start = d && differs(d.fields, memory) ? d : { base: memory.version, fields: fieldsOf(memory) };
      return { ...start, fields: { ...start.fields, ...patch } };
    });
  return {
    fields,
    changed,
    base,
    // Someone saved after the edit began: saving with base is refused until the person picks a side.
    behind: changed && memory.version !== base,
    edit,
    discard: () => setDraft(null),
  };
};
