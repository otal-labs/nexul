import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";

import type { Approval } from "@nexul/client-core/approval";

import { FormTextarea } from "@/components/ticket/FormTextarea";
import { Button } from "@/components/ui/button";
import { useDecideApproval } from "@/hooks/ApprovalHooks";

const DecideSchema = z.object({ reason: z.string().max(500, "A reason is at most 500 characters") });

// Approve runs the call once; Deny tells the agent the reason, when one is given.
export const ApprovalDecideForm = ({ approval }: { approval: Approval }) => {
  const decide = useDecideApproval(approval);
  const form = useForm<z.infer<typeof DecideSchema>>({ defaultValues: { reason: "" }, resolver: zodResolver(DecideSchema) });
  const answer = (approve: boolean) => form.handleSubmit(({ reason }) => decide.mutate({ approve, reason }));
  const busy = decide.isPending;
  return (
    <form onSubmit={answer(true)} className="space-y-3">
      <FormTextarea control={form.control} name="reason" label="Reason, if you deny it" placeholder="Told to the agent" rows={2} className="resize-none" />
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" variant="outline" disabled={busy} onClick={answer(false)}>
          Deny
        </Button>
        <Button type="submit" disabled={busy}>
          Approve once
        </Button>
      </div>
    </form>
  );
};
