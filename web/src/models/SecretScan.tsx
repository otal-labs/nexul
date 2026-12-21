import { z } from "zod";

import { DISMISS_REASON_MAX } from "@nexul/client-core/secretFindings";

export const DismissFindingFormSchema = z.object({
  reason: z.string().trim().min(1, "Say why it is no secret, or that it was rotated.").max(DISMISS_REASON_MAX),
});

export type DismissFindingFormData = z.infer<typeof DismissFindingFormSchema>;
