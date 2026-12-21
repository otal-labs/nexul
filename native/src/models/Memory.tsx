import type { MemoryPublishFields } from "@nexul/client-core/memoryPublish";

// What the phone reads of internal/memory's Memory (GET /api/memories): read-only, so no write fields.
export interface Memory extends MemoryPublishFields {
  id: string;
  workspace_id: string;
  project_id: string;
  title: string;
  when_to_use: string;
  body: string;
  version: number;
  updated_at: string;
}
