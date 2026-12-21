// The fields of a memory (GET /api/memories) that say which copy agents read.
export interface MemoryPublishFields {
  // "draft" until a person publishes it; agents read only the published copy.
  state: "draft" | "published";
  // The saved text is ahead of the copy agents read, so it waits for someone to publish it.
  unpublished_changes: boolean;
  // The version agents read; 0 while it was never published.
  published_version: number;
}

// Which copy agents read, in the same words on the web and the phone; waiting is the amber dot.
export const memoryPublishState = (memory: MemoryPublishFields): { label: string; waiting: boolean } => {
  const waiting = memory.unpublished_changes;
  if (memory.state === "draft") return { label: "Draft · agents don't read it yet", waiting };
  if (waiting) return { label: `Unpublished changes · agents read version ${memory.published_version}`, waiting };
  return { label: "Published", waiting };
};
