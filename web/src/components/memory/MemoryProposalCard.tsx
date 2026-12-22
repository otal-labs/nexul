import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { Link } from "react-router";

import type { MemoryProposal } from "@nexul/client-core/memoryProposal";
import { showInvisible } from "@nexul/client-core/visibleText";

import { ActionButton } from "@/components/action/ActionButton";
import { formatUpdatedAgo } from "@/components/doc/docTime";
import { FormInput } from "@/components/FormInput";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { useAcceptMemoryProposal, useDismissMemoryProposal } from "@/hooks/MemoryProposalHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { AcceptProposalSchema, type AcceptProposalFormData } from "@/models/MemoryProposal";
import { formatDateParts } from "@/utils/TimeUtility";

interface MemoryProposalCardProps {
  proposal: MemoryProposal;
}

// The lesson is editable before it becomes a memory; the evidence beside it is read-only and never saved with it.
export const MemoryProposalCard = ({ proposal }: MemoryProposalCardProps) => {
  const wsPath = useWorkspacePath();
  const accept = useAcceptMemoryProposal(proposal.project_id);
  const dismiss = useDismissMemoryProposal(proposal.project_id);
  const busy = accept.isPending || dismiss.isPending;
  const formId = `memory-proposal-${proposal.id}`;
  const form = useForm<AcceptProposalFormData>({
    resolver: zodResolver(AcceptProposalSchema),
    defaultValues: { title: proposal.title, when_to_use: proposal.when_to_use, body: proposal.body },
  });
  const by = proposal.proposed_via === "mcp" ? "An agent run proposed this" : "Proposed";

  return (
    <article aria-label={proposal.title} className="space-y-3 rounded-lg border border-border bg-card p-3 sm:p-4">
      <p className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
        <span>{by} from</span>
        <Link to={wsPath(`/tickets/${proposal.ticket_id}`)} className="font-mono text-foreground underline-offset-2 hover:underline">
          {proposal.ticket_key}
        </Link>
        <span>
          · {formatUpdatedAgo(proposal.proposed_at)} · expires {formatDateParts(new Date(proposal.expires_at), { month: "short", day: "numeric" })}
        </span>
      </p>
      <p className="text-xs text-muted-foreground">
        The lesson and the evidence may come from text someone outside the team wrote, such as a log, an error message or a mailed ticket.
      </p>
      {proposal.evidence !== "" && (
        <div>
          <p className="text-xs text-muted-foreground">Evidence, quoted from the failure; it stays here</p>
          <pre className="mt-1 max-h-48 overflow-auto rounded-md bg-surface-2 p-2 font-mono text-xs break-words whitespace-pre-wrap">{showInvisible(proposal.evidence)}</pre>
        </div>
      )}
      <form
        id={formId}
        className="space-y-3"
        onSubmit={form.handleSubmit((text) => accept.mutate({ id: proposal.id, ...text }))}
      >
        <FormInput control={form.control} name="title" id={`${formId}-title`} label="Title" />
        <FormInput control={form.control} name="when_to_use" id={`${formId}-when`} label="When to use" />
        <FormTextarea control={form.control} name="body" id={`${formId}-body`} label="Lesson" rows={4} className="bg-transparent" />
      </form>
      <div className="flex items-center justify-end gap-2">
        <ActionButton
          permission="memories:write"
          projectId={proposal.project_id}
          verb="dismiss memory proposals"
          variant="ghost"
          size="sm"
          loading={dismiss.isPending}
          disabled={busy}
          onClick={() => dismiss.mutate(proposal.id)}
        >
          Dismiss
        </ActionButton>
        <ActionButton
          permission="memories:write"
          projectId={proposal.project_id}
          verb="accept memory proposals"
          size="sm"
          type="submit"
          form={formId}
          loading={accept.isPending}
          disabled={busy}
        >
          Accept
        </ActionButton>
      </div>
    </article>
  );
};
