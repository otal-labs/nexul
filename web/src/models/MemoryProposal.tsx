import { z } from "zod";

// A lesson drafted from a failure's ticket that no run reads until a person accepts it (internal/memories/proposals.go).
export interface MemoryProposal {
  id: string;
  workspace_id: string;
  project_id: string;
  ticket_id: string;
  ticket_key: string;
  title: string;
  when_to_use: string;
  /** The exact markdown the memory gets on accept. */
  body: string;
  /** Quoted log lines or errors shown beside the lesson, never saved in the memory. */
  evidence: string;
  /** "mcp" when an agent run proposed it. */
  proposed_via?: string;
  proposed_at: string;
  expires_at: string;
}

export const AcceptProposalSchema = z.object({
  title: z.string().trim().min(1, "A title is required"),
  when_to_use: z.string().trim(),
  body: z.string().trim().min(1, "The lesson can't be empty"),
});

export type AcceptProposalFormData = z.infer<typeof AcceptProposalSchema>;
