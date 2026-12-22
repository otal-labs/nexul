import { z } from "zod";

export const AcceptProposalSchema = z.object({
  title: z.string().trim().min(1, "A title is required"),
  when_to_use: z.string().trim(),
  body: z.string().trim().min(1, "The lesson can't be empty"),
});

export type AcceptProposalFormData = z.infer<typeof AcceptProposalSchema>;
