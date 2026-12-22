import { useState } from "react";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PRDiffView } from "@/components/diff/PRDiffView";
import { PRChip } from "@/components/ticket/PRChip";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useFetchPRDiff } from "@/hooks/DiffHooks";
import type { PRLink, Ticket } from "@/models/Ticket";

interface TicketChangesTabProps {
  ticket: Ticket;
  workspaceId: string;
  /** The ticket's linked pull requests, at least one. */
  prs: PRLink[];
}

const prKey = (pr: PRLink) => `${pr.owner}/${pr.repo}#${pr.number}`;

// Opens on the newest open pull request, the one under review.
const firstShown = (prs: PRLink[]) => prs.filter((pr) => pr.state === "open").at(-1) ?? prs.at(-1);

export const TicketChangesTab = ({ ticket, workspaceId, prs }: TicketChangesTabProps) => {
  const [picked, setPicked] = useState<string>();
  const pr = prs.find((p) => prKey(p) === picked) ?? firstShown(prs);
  if (!pr) return null;

  return (
    <div className="space-y-4 pt-4">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        {prs.length > 1 && (
          <Select value={prKey(pr)} onValueChange={setPicked}>
            <SelectTrigger aria-label="Pull request" className="w-auto max-w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {prs.map((p) => (
                <SelectItem key={prKey(p)} value={prKey(p)}>
                  {prKey(p)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <PRChip pr={pr} />
        <span dir="auto" className="min-w-0 truncate" title={pr.title}>
          {pr.title}
        </span>
      </div>
      <PRChanges key={prKey(pr)} ticket={ticket} workspaceId={workspaceId} pr={pr} />
    </div>
  );
};

const PRChanges = ({ ticket, workspaceId, pr }: Omit<TicketChangesTabProps, "prs"> & { pr: PRLink }) => {
  const { data: diff, isPending, error } = useFetchPRDiff(ticket.id, pr);
  return (
    <>
      {isPending && <LoadingDisplay />}
      {error && !diff && <ErrorDisplay error={error} />}
      {diff && <PRDiffView key={diff.head_sha} ticket={ticket} workspaceId={workspaceId} pr={pr} diff={diff} />}
    </>
  );
};
